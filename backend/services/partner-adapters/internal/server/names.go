package server

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

// ResolveAccountName returns the payout partner's name on record for an
// account. A partner that is down (or forced DOWN from the ops panel) is
// Unavailable, so the app can say "try again" rather than "not found".
func (s *Server) ResolveAccountName(ctx context.Context, req *partneradaptersv1.ResolveAccountNameRequest) (*partneradaptersv1.ResolveAccountNameResponse, error) {
	if req.GetPartnerId() == "" || req.GetAccountReference() == "" {
		return nil, status.Error(codes.InvalidArgument, "partner_id and account_reference are required")
	}
	if _, err := s.Registry.Mode(ctx, registry.CapabilityPayout, req.GetPartnerId()); err != nil {
		return nil, status.Errorf(codes.Internal, "resolve mode: %v", err)
	}
	res, err := s.Names.ResolveAccountName(ctx, adapters.AccountNameRequest{
		PartnerID:  req.GetPartnerId(),
		AccountRef: req.GetAccountReference(),
		BankCode:   req.GetBankCode(),
	})
	switch {
	case errors.Is(err, simulated.ErrPartnerUnreachable), errors.Is(err, simulated.ErrDeclined):
		return nil, status.Error(codes.Unavailable, failureReason(err))
	case err != nil:
		return nil, status.Errorf(codes.Internal, "resolve account name: %v", err)
	}
	return &partneradaptersv1.ResolveAccountNameResponse{Found: res.Found, ResolvedName: res.Name, Simulated: res.Simulated}, nil
}
