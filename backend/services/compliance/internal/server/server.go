// Package server implements compliancev1.ComplianceServiceServer over
// internal/compliance.Service.
package server

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	tfrv1 "github.com/borderless/backend/gen/go/tfr/v1"
	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/limits"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// Server implements compliancev1.ComplianceServiceServer.
type Server struct {
	compliancev1.UnimplementedComplianceServiceServer

	Compliance *compliance.Service
	// Kyc serves RecordKycReview and GetKycStatus.
	Kyc *kyc.Service
	// Travel serves GetTravelInformation.
	Travel *travel.Service
	// Tiers serves GetAccountTier and SetAccountTier (staff only).
	Tiers TierAdmin
	// Monitoring serves operator-only transaction monitoring workflows.
	Monitoring Reporter
}

// Reporter records suspicious-activity reports from monitoring cases.
type Reporter interface {
	FileReport(ctx context.Context, caseID, key, actor, narrative string) (monitoring.Report, error)
}

// TierAdmin reads and changes a sender's limit tier.
type TierAdmin interface {
	TierOf(ctx context.Context, userID string) (limits.Tier, error)
	SetTier(ctx context.Context, userID string, tier limits.Tier, setBy, reason, requestID string) error
}

// New returns a Server wrapping the given compliance.Service.
func New(svc *compliance.Service) *Server {
	return &Server{Compliance: svc}
}

var _ compliancev1.ComplianceServiceServer = (*Server)(nil)

// CheckTransfer implements compliancev1.ComplianceServiceServer.
func (s *Server) CheckTransfer(ctx context.Context, req *compliancev1.CheckTransferRequest) (*compliancev1.CheckTransferResponse, error) {
	if req.GetTransferId() == "" || req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "transfer_id and user_id are required")
	}
	if req.GetPayeeAccount() != "" && (req.GetDeviceId() == "" || req.GetSessionId() == "") {
		return &compliancev1.CheckTransferResponse{
			Outcome:             compliancev1.Outcome_OUTCOME_REFUSED,
			RefusalCode:         "FRAUD_DEVICE_CONTEXT_UNAVAILABLE",
			PlainLanguageReason: "We couldn't verify this device session. Please sign in again.",
		}, nil
	}

	result, err := s.Compliance.CheckTransferTo(ctx, req.GetTransferId(), req.GetUserId(), compliance.Money{
		AmountMinorUnits: req.GetAmount().GetMinorUnits(),
		Currency:         req.GetAmount().GetCurrencyCode(),
	}, compliance.Beneficiary{RecipientID: req.GetRecipientId(), Name: req.GetRecipientName(), Account: req.GetPayeeAccount()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "check transfer: %v", err)
	}

	resp := &compliancev1.CheckTransferResponse{
		Outcome:             toProtoOutcome(result.Outcome),
		HoldId:              result.HoldID,
		PlainLanguageReason: result.PlainLanguageReason,
		RefusalCode:         result.RefusalCode,
	}
	if !result.EstimatedClearBy.IsZero() {
		resp.EstimatedClearBy = result.EstimatedClearBy.Format(time.RFC3339)
	}
	return resp, nil
}

// ClearHold implements compliancev1.ComplianceServiceServer.
func (s *Server) ClearHold(ctx context.Context, req *compliancev1.ClearHoldRequest) (*compliancev1.ClearHoldResponse, error) {
	if req.GetHoldId() == "" {
		return nil, status.Error(codes.InvalidArgument, "hold_id is required")
	}

	h, err := s.Compliance.ClearHold(ctx, req.GetHoldId(), req.GetClearedBy())
	if errors.Is(err, compliance.ErrHoldUnderScreeningReview) {
		return nil, status.Errorf(codes.FailedPrecondition, "hold %s is linked to a screening case that is not resolved as a false positive", req.GetHoldId())
	}
	if errors.Is(err, compliance.ErrHoldNotClearable) {
		return nil, status.Errorf(codes.FailedPrecondition, "hold %s not found or not currently held", req.GetHoldId())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "clear hold: %v", err)
	}

	return &compliancev1.ClearHoldResponse{HoldId: h.ID, Outcome: toProtoOutcome(h.Outcome)}, nil
}

// GetHoldStatus implements compliancev1.ComplianceServiceServer.
func (s *Server) GetHoldStatus(ctx context.Context, req *compliancev1.GetHoldStatusRequest) (*compliancev1.GetHoldStatusResponse, error) {
	if req.GetHoldId() == "" {
		return nil, status.Error(codes.InvalidArgument, "hold_id is required")
	}

	h, found, err := s.Compliance.GetHoldStatus(ctx, req.GetHoldId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get hold status: %v", err)
	}
	if !found {
		return nil, status.Errorf(codes.NotFound, "hold %s not found", req.GetHoldId())
	}

	return &compliancev1.GetHoldStatusResponse{
		HoldId:              h.ID,
		Outcome:             toProtoOutcome(h.Outcome),
		PlainLanguageReason: h.Reason,
	}, nil
}

func toProtoOutcome(o compliance.Outcome) compliancev1.Outcome {
	switch o {
	case compliance.OutcomeApproved:
		return compliancev1.Outcome_OUTCOME_APPROVED
	case compliance.OutcomeHeld:
		return compliancev1.Outcome_OUTCOME_HELD
	case compliance.OutcomeRefused:
		return compliancev1.Outcome_OUTCOME_REFUSED
	default:
		return compliancev1.Outcome_OUTCOME_UNSPECIFIED
	}
}

// GetTravelInformation implements compliancev1.ComplianceServiceServer.
// The response is personal data: it is never logged, and the service is
// not reachable from the apps.
func (s *Server) GetTravelInformation(ctx context.Context, req *compliancev1.GetTravelInformationRequest) (*compliancev1.GetTravelInformationResponse, error) {
	if req.GetTransferId() == "" {
		return nil, status.Error(codes.InvalidArgument, "transfer_id is required")
	}
	if s.Travel == nil {
		return nil, status.Error(codes.Unimplemented, "travel information is not configured")
	}
	rec, err := s.Travel.Get(ctx, req.GetTransferId())
	switch {
	case errors.Is(err, travel.ErrNotFound):
		return nil, status.Errorf(codes.NotFound, "no travel information for transfer %s", req.GetTransferId())
	case errors.Is(err, travel.ErrUnreadable):
		return nil, status.Error(codes.FailedPrecondition, "travel information for this transfer is no longer available")
	case err != nil:
		return nil, status.Error(codes.Internal, "get travel information")
	}
	band := tfrv1.Band_BAND_BELOW_THRESHOLD
	if rec.Band == tfr.BandAtOrAboveThreshold {
		band = tfrv1.Band_BAND_AT_OR_ABOVE_THRESHOLD
	}
	i := rec.Info
	return &compliancev1.GetTravelInformationResponse{Information: &tfrv1.TravelInformation{
		TransferId: rec.TransferID, Band: band,
		Amount:    &commonv1.Money{MinorUnits: rec.AmountMinor, CurrencyCode: rec.Currency},
		PayerName: i.PayerName, PayerCustomerId: i.PayerCustomerID, PayerAccount: i.PayerAccount,
		PayerDateOfBirth: i.PayerDateOfBirth, PayerCountry: i.PayerCountry, PayerIdentityVerified: i.PayerIdentityVerified,
		PayeeName: i.PayeeName, PayeeAccount: i.PayeeAccount,
	}}, nil
}

// ListOpenHolds implements compliancev1.ComplianceServiceServer.
func (s *Server) ListOpenHolds(ctx context.Context, req *compliancev1.ListOpenHoldsRequest) (*compliancev1.ListOpenHoldsResponse, error) {
	if req.GetLimit() < 0 || req.GetLimit() > compliance.MaxOpenHolds {
		return nil, status.Errorf(codes.InvalidArgument, "limit must be between 0 and %d", compliance.MaxOpenHolds)
	}
	holds, err := s.Compliance.ListOpenHolds(ctx, req.GetUserId(), int(req.GetLimit()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list open holds: %v", err)
	}
	out := make([]*compliancev1.Hold, len(holds))
	for i, h := range holds {
		out[i] = &compliancev1.Hold{
			HoldId: h.ID, TransferId: h.TransferID, UserId: h.UserID, Outcome: toProtoOutcome(h.Outcome),
			PlainLanguageReason: h.Reason, CreatedAt: h.CreatedAt.UTC().Format(time.RFC3339),
			EstimatedClearBy: h.EstimatedClearBy.UTC().Format(time.RFC3339),
		}
	}
	return &compliancev1.ListOpenHoldsResponse{Holds: out}, nil
}

// GetAccountTier implements compliancev1.ComplianceServiceServer.
func (s *Server) GetAccountTier(ctx context.Context, req *compliancev1.GetAccountTierRequest) (*compliancev1.GetAccountTierResponse, error) {
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}
	if s.Tiers == nil {
		return nil, status.Error(codes.Unimplemented, "account tiers are not configured")
	}
	tier, err := s.Tiers.TierOf(ctx, req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.Internal, "get account tier")
	}
	return &compliancev1.GetAccountTierResponse{Tier: string(tier)}, nil
}

// SetAccountTier implements compliancev1.ComplianceServiceServer.
func (s *Server) SetAccountTier(ctx context.Context, req *compliancev1.SetAccountTierRequest) (*compliancev1.SetAccountTierResponse, error) {
	tier := limits.Tier(req.GetTier())
	if req.GetUserId() == "" || req.GetSetBy() == "" || req.GetReason() == "" || req.GetRequestId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id, set_by, reason and request_id are required")
	}
	if tier != limits.TierStandard && tier != limits.TierEnhanced {
		return nil, status.Error(codes.InvalidArgument, "tier must be STANDARD or ENHANCED")
	}
	if s.Tiers == nil {
		return nil, status.Error(codes.Unimplemented, "account tiers are not configured")
	}
	if err := s.Tiers.SetTier(ctx, req.GetUserId(), tier, req.GetSetBy(), req.GetReason(), req.GetRequestId()); err != nil {
		return nil, status.Error(codes.Internal, "set account tier")
	}
	cur, err := s.Tiers.TierOf(ctx, req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.Internal, "get account tier")
	}
	return &compliancev1.SetAccountTierResponse{Tier: string(cur)}, nil
}
