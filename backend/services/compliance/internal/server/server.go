// Package server implements compliancev1.ComplianceServiceServer over
// internal/compliance.Service.
package server

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// Server implements compliancev1.ComplianceServiceServer.
type Server struct {
	compliancev1.UnimplementedComplianceServiceServer

	Compliance *compliance.Service
	// Kyc serves RecordKycReview and GetKycStatus.
	Kyc *kyc.Service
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

	result, err := s.Compliance.CheckTransferTo(ctx, req.GetTransferId(), req.GetUserId(), compliance.Money{
		AmountMinorUnits: req.GetAmount().GetMinorUnits(),
		Currency:         req.GetAmount().GetCurrencyCode(),
	}, compliance.Beneficiary{RecipientID: req.GetRecipientId(), Name: req.GetRecipientName()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "check transfer: %v", err)
	}

	resp := &compliancev1.CheckTransferResponse{
		Outcome:             toProtoOutcome(result.Outcome),
		HoldId:              result.HoldID,
		PlainLanguageReason: result.PlainLanguageReason,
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
	default:
		return compliancev1.Outcome_OUTCOME_UNSPECIFIED
	}
}
