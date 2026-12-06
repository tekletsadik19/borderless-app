// Package server is growth's gRPC surface. The caller is the x-user-id the
// api-gateway sets after verifying the bearer token.
package server

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	growthv1 "github.com/borderless/backend/gen/go/growth/v1"
	"github.com/borderless/backend/services/growth/internal/referral"
)

// Server implements growthv1.GrowthServiceServer.
type Server struct {
	growthv1.UnimplementedGrowthServiceServer
	Svc *referral.Service
}

func user(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			return strings.TrimSpace(v[0]), nil
		}
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

func eur(minor int64) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: referral.Currency, MinorUnits: minor}
}

// GetReferralCode implements growthv1.GrowthServiceServer.
func (s *Server) GetReferralCode(ctx context.Context, _ *growthv1.GetReferralCodeRequest) (*growthv1.GetReferralCodeResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.Svc.Code(ctx, u)
	if errors.Is(err, referral.ErrNotVerified) {
		return nil, status.Error(codes.FailedPrecondition, "verify your identity to get a referral code")
	} else if err != nil {
		return nil, status.Error(codes.Internal, "could not get code")
	}
	return &growthv1.GetReferralCodeResponse{Code: c, RewardEach: eur(referral.RewardEach), QualifyingAmount: eur(referral.QualifyingAmount)}, nil
}

var statuses = map[referral.Status]growthv1.ReferralStatus{
	referral.Pending: growthv1.ReferralStatus_REFERRAL_STATUS_PENDING, referral.Rewarded: growthv1.ReferralStatus_REFERRAL_STATUS_REWARDED,
	referral.Rejected: growthv1.ReferralStatus_REFERRAL_STATUS_REJECTED,
}

func toProto(r referral.Referral) *growthv1.Referral {
	out := &growthv1.Referral{ReferralId: r.ID, Status: statuses[r.Status], Reason: r.Reason, CreatedAtUnix: r.CreatedAt.Unix()}
	if r.Status == referral.Rewarded {
		out.Reward = eur(referral.RewardEach)
	}
	return out
}

// RedeemReferralCode implements growthv1.GrowthServiceServer.
func (s *Server) RedeemReferralCode(ctx context.Context, req *growthv1.RedeemReferralCodeRequest) (*growthv1.RedeemReferralCodeResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Redeem(ctx, u, req.GetCode())
	switch {
	case errors.Is(err, referral.ErrUnknownCode):
		return nil, status.Error(codes.NotFound, "that code does not exist")
	case errors.Is(err, referral.ErrOwnCode):
		return nil, status.Error(codes.InvalidArgument, "you cannot use your own code")
	case errors.Is(err, referral.ErrAlreadyReferred):
		return nil, status.Error(codes.AlreadyExists, "you already used a referral code")
	case err != nil:
		return nil, status.Error(codes.Internal, "could not redeem code")
	}
	return &growthv1.RedeemReferralCodeResponse{Referral: toProto(r)}, nil
}

// GetReferralSummary implements growthv1.GrowthServiceServer.
func (s *Server) GetReferralSummary(ctx context.Context, _ *growthv1.GetReferralSummaryRequest) (*growthv1.GetReferralSummaryResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := s.Svc.Store.ListByReferrer(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list referrals")
	}
	earned, err := s.Svc.Store.Earned(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not total rewards")
	}
	out := &growthv1.GetReferralSummaryResponse{Earned: eur(earned)}
	for _, r := range rs {
		out.Referrals = append(out.Referrals, toProto(r))
	}
	if mine, ok, err := s.Svc.Store.ReferralOf(ctx, u); err == nil && ok {
		out.MyReferral = toProto(mine)
	}
	return out, nil
}
