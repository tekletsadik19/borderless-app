package server

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// ListPayouts returns the payouts we instructed a partner to make in a
// window: our side of reconciliation.
func (s *Server) ListPayouts(ctx context.Context, req *partneradaptersv1.ListPayoutsRequest) (*partneradaptersv1.ListPayoutsResponse, error) {
	if req.GetPartnerId() == "" || req.GetToUnix() <= req.GetFromUnix() {
		return nil, status.Error(codes.InvalidArgument, "partner_id and a from/to window are required")
	}
	recs, err := s.Transactions.ListPayouts(ctx, req.GetPartnerId(), time.Unix(req.GetFromUnix(), 0).UTC(), time.Unix(req.GetToUnix(), 0).UTC())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list payouts: %v", err)
	}
	out := make([]*partneradaptersv1.PayoutRecord, len(recs))
	for i, r := range recs {
		out[i] = &partneradaptersv1.PayoutRecord{
			PayoutId: r.ID, TransferId: r.TransferID, IdempotencyKey: r.IdempotencyKey,
			Amount: &commonv1.Money{CurrencyCode: r.Currency, MinorUnits: r.AmountMinorUnits},
			Status: toProtoPayoutStatus(r.Status), Simulated: r.Simulated, CreatedAtUnix: r.CreatedAt.Unix(),
		}
	}
	return &partneradaptersv1.ListPayoutsResponse{Payouts: out}, nil
}

// GetPayoutStatement returns the partner's statement for a value date.
func (s *Server) GetPayoutStatement(ctx context.Context, req *partneradaptersv1.GetPayoutStatementRequest) (*partneradaptersv1.GetPayoutStatementResponse, error) {
	day, err := time.Parse(time.DateOnly, req.GetValueDate())
	if req.GetPartnerId() == "" || err != nil {
		return nil, status.Error(codes.InvalidArgument, "partner_id and value_date (YYYY-MM-DD) are required")
	}
	if s.Statements == nil {
		return nil, status.Error(codes.Unimplemented, "no statement source configured")
	}
	if err := s.simulatedOnly(ctx, registry.CapabilityPayout, req.GetPartnerId()); err != nil {
		return nil, err
	}
	st, err := s.Statements.GetPayoutStatement(ctx, req.GetPartnerId(), day)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "fetch statement: %v", err)
	}
	lines := make([]*partneradaptersv1.StatementLine, len(st.Lines))
	for i, l := range st.Lines {
		lines[i] = &partneradaptersv1.StatementLine{
			PartnerReference: l.PartnerReference, OurReference: l.OurReference, ValueDate: l.ValueDate,
			Amount: &commonv1.Money{CurrencyCode: l.Amount.Currency, MinorUnits: l.Amount.AmountMinorUnits},
		}
	}
	return &partneradaptersv1.GetPayoutStatementResponse{Lines: lines, Raw: st.Raw, ContentType: st.ContentType, Simulated: st.Simulated}, nil
}
