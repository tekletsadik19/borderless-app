package server

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// DepositYield moves funds into the yield partner.
func (s *Server) DepositYield(ctx context.Context, req *partneradaptersv1.DepositYieldRequest) (*partneradaptersv1.DepositYieldResponse, error) {
	res, reason, err := s.moveYield(ctx, req.GetIdempotencyKey(), req.GetPartnerId(), req.GetAmount(), s.Yield.Deposit)
	if err != nil {
		return nil, err
	}
	return &partneradaptersv1.DepositYieldResponse{
		YieldId: res.YieldID, Status: toProtoYieldStatus(res.Status), Simulated: res.Simulated, FailureReason: reason,
	}, nil
}

// RedeemYield moves funds out of the yield partner.
func (s *Server) RedeemYield(ctx context.Context, req *partneradaptersv1.RedeemYieldRequest) (*partneradaptersv1.RedeemYieldResponse, error) {
	res, reason, err := s.moveYield(ctx, req.GetIdempotencyKey(), req.GetPartnerId(), req.GetAmount(), s.Yield.Redeem)
	if err != nil {
		return nil, err
	}
	return &partneradaptersv1.RedeemYieldResponse{
		YieldId: res.YieldID, Status: toProtoYieldStatus(res.Status), Simulated: res.Simulated, FailureReason: reason,
	}, nil
}

func (s *Server) moveYield(
	ctx context.Context, key, partnerID string, amount *commonv1.Money,
	move func(context.Context, adapters.YieldRequest) (adapters.YieldResult, error),
) (adapters.YieldResult, string, error) {
	if key == "" || partnerID == "" {
		return adapters.YieldResult{}, "", status.Error(codes.InvalidArgument, "idempotency_key and partner_id are required")
	}
	if amount.GetMinorUnits() <= 0 {
		return adapters.YieldResult{}, "", status.Error(codes.InvalidArgument, "amount must be positive")
	}
	if err := s.simulatedOnly(ctx, registry.CapabilityYield, partnerID); err != nil {
		return adapters.YieldResult{}, "", err
	}

	res, callErr := move(ctx, adapters.YieldRequest{IdempotencyKey: key, PartnerID: partnerID, Amount: toDomainMoney(amount)})
	if callErr != nil && res.YieldID == "" {
		return adapters.YieldResult{}, "", status.Errorf(codes.Internal, "yield move: %v", callErr)
	}
	return res, failureReason(callErr), nil
}

// GetYieldBalance returns the partner-side balance for reconciliation.
func (s *Server) GetYieldBalance(ctx context.Context, req *partneradaptersv1.GetYieldBalanceRequest) (*partneradaptersv1.GetYieldBalanceResponse, error) {
	if req.GetPartnerId() == "" || req.GetCurrencyCode() == "" {
		return nil, status.Error(codes.InvalidArgument, "partner_id and currency_code are required")
	}
	if err := s.simulatedOnly(ctx, registry.CapabilityYield, req.GetPartnerId()); err != nil {
		return nil, err
	}
	bal, err := s.Yield.GetBalance(ctx, req.GetPartnerId(), req.GetCurrencyCode())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get yield balance: %v", err)
	}
	return &partneradaptersv1.GetYieldBalanceResponse{
		Balance:   &commonv1.Money{CurrencyCode: bal.Currency, MinorUnits: bal.AmountMinorUnits},
		Simulated: true,
	}, nil
}

// GetYieldRate returns the partner's current variable rate.
func (s *Server) GetYieldRate(ctx context.Context, req *partneradaptersv1.GetYieldRateRequest) (*partneradaptersv1.GetYieldRateResponse, error) {
	if req.GetPartnerId() == "" || req.GetCurrencyCode() == "" {
		return nil, status.Error(codes.InvalidArgument, "partner_id and currency_code are required")
	}
	if err := s.simulatedOnly(ctx, registry.CapabilityYield, req.GetPartnerId()); err != nil {
		return nil, err
	}
	rate, err := s.Yield.GetRate(ctx, req.GetPartnerId(), req.GetCurrencyCode())
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "get yield rate: %v", err)
	}
	return &partneradaptersv1.GetYieldRateResponse{
		AnnualBasisPoints: rate.AnnualBasisPoints, CurrencyCode: rate.Currency, AsOfUnix: rate.AsOfUnix, Simulated: rate.Simulated,
	}, nil
}

func toProtoYieldStatus(s adapters.YieldStatus) partneradaptersv1.YieldStatus {
	switch s {
	case adapters.YieldStatusPending:
		return partneradaptersv1.YieldStatus_YIELD_STATUS_PENDING
	case adapters.YieldStatusSettled:
		return partneradaptersv1.YieldStatus_YIELD_STATUS_SETTLED
	case adapters.YieldStatusFailed:
		return partneradaptersv1.YieldStatus_YIELD_STATUS_FAILED
	default:
		return partneradaptersv1.YieldStatus_YIELD_STATUS_UNSPECIFIED
	}
}
