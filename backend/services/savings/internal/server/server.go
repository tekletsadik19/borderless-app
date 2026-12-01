// Package server implements savingsv1.SavingsServiceServer over the
// savings domain service.
package server

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	savingsv1 "github.com/borderless/backend/gen/go/savings/v1"
	"github.com/borderless/backend/services/savings/internal/savings"
)

// DemoUserID is the user used when a request carries no x-user-id
// metadata AND AllowDemoUser is set. Until identity-auth issues real
// sessions through the gateway (GitHub issue #14) local development
// needs it; production leaves AllowDemoUser off.
const DemoUserID = "demo-user"

// Server implements savingsv1.SavingsServiceServer.
type Server struct {
	savingsv1.UnimplementedSavingsServiceServer

	Svc           *savings.Service
	AllowDemoUser bool
}

// New returns a Server.
func New(svc *savings.Service, allowDemoUser bool) *Server {
	return &Server{Svc: svc, AllowDemoUser: allowDemoUser}
}

var _ savingsv1.SavingsServiceServer = (*Server)(nil)

func (s *Server) userID(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && v[0] != "" {
			return v[0], nil
		}
	}
	if s.AllowDemoUser {
		return DemoUserID, nil
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

var errPotsLater = status.Error(codes.Unimplemented, "Family Pot yield is not available yet")

func toMoney(m savings.Money) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}

func fromMoney(m *commonv1.Money) savings.Money {
	return savings.Money{AmountMinorUnits: m.GetMinorUnits(), Currency: m.GetCurrencyCode()}
}

// GetSavings implements savingsv1.SavingsServiceServer.
func (s *Server) GetSavings(ctx context.Context, req *savingsv1.GetSavingsRequest) (*savingsv1.GetSavingsResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetPotId() != "" {
		return nil, errPotsLater
	}
	o, err := s.Svc.Overview(ctx, uid, req.GetCurrencyCode())
	if err != nil {
		return nil, mapErr(err)
	}
	resp := &savingsv1.GetSavingsResponse{
		Balance:           toMoney(o.Balance),
		AnnualBasisPoints: o.Rate.AnnualBasisPoints,
		RateAsOfUnix:      o.Rate.AsOfUnix,
		EarnedThisMonth:   toMoney(o.EarnedThisMonth),
		YieldEnabled:      o.YieldEnabled,
		Simulated:         o.Rate.Simulated,
	}
	for _, c := range o.RecentCredits {
		resp.RecentCredits = append(resp.RecentCredits, &savingsv1.YieldCredit{
			Amount: &commonv1.Money{CurrencyCode: o.Balance.Currency, MinorUnits: c.Amount}, Date: c.Date,
		})
	}
	return resp, nil
}

// MoveToSavings implements savingsv1.SavingsServiceServer.
func (s *Server) MoveToSavings(ctx context.Context, req *savingsv1.MoveToSavingsRequest) (*savingsv1.MoveToSavingsResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetPotId() != "" {
		return nil, errPotsLater
	}
	res, err := s.Svc.Deposit(ctx, uid, req.GetIdempotencyKey(), fromMoney(req.GetAmount()))
	if err != nil {
		return nil, mapErr(err)
	}
	return &savingsv1.MoveToSavingsResponse{Status: toStatus(res.Status), SavingsBalance: toMoney(res.Balance), FailureReason: res.FailureReason}, nil
}

// WithdrawFromSavings implements savingsv1.SavingsServiceServer.
func (s *Server) WithdrawFromSavings(ctx context.Context, req *savingsv1.WithdrawFromSavingsRequest) (*savingsv1.WithdrawFromSavingsResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetPotId() != "" {
		return nil, errPotsLater
	}
	res, err := s.Svc.Withdraw(ctx, uid, req.GetIdempotencyKey(), fromMoney(req.GetAmount()))
	if err != nil {
		return nil, mapErr(err)
	}
	return &savingsv1.WithdrawFromSavingsResponse{Status: toStatus(res.Status), SavingsBalance: toMoney(res.Balance), FailureReason: res.FailureReason}, nil
}

// SetPotYield implements savingsv1.SavingsServiceServer.
func (s *Server) SetPotYield(context.Context, *savingsv1.SetPotYieldRequest) (*savingsv1.SetPotYieldResponse, error) {
	return nil, errPotsLater
}

func toStatus(s savings.MoveStatus) savingsv1.MoveStatus {
	switch s {
	case savings.MoveSettled:
		return savingsv1.MoveStatus_MOVE_STATUS_SETTLED
	case savings.MoveFailed:
		return savingsv1.MoveStatus_MOVE_STATUS_FAILED
	default:
		return savingsv1.MoveStatus_MOVE_STATUS_UNSPECIFIED
	}
}

// mapErr turns domain errors into gRPC codes. Anything unrecognized is
// Unavailable, not Internal: a retry with the same idempotency key is
// always safe, and that is what the client should do.
func mapErr(err error) error {
	switch {
	case errors.Is(err, savings.ErrInvalidAmount), errors.Is(err, savings.ErrUnsupportedCurrency), errors.Is(err, savings.ErrMissingKey):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, savings.ErrKeyReusedWithChanges):
		return status.Error(codes.AlreadyExists, err.Error())
	default:
		return status.Error(codes.Unavailable, "temporarily unavailable, retry with the same idempotency key")
	}
}
