// Package server is the internal gRPC surface of reconciliation/v1, used
// by the back office. It is never exposed to the apps.
package server

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/recon"
	"github.com/borderless/backend/services/reconciliation/internal/runner"
)

// Server implements reconciliationv1.ReconciliationServiceServer.
type Server struct {
	reconciliationv1.UnimplementedReconciliationServiceServer
	Runner *runner.Runner
	Store  *postgres.Store
}

var _ reconciliationv1.ReconciliationServiceServer = (*Server)(nil)

// RunReconciliation implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) RunReconciliation(ctx context.Context, req *reconciliationv1.RunReconciliationRequest) (*reconciliationv1.RunReconciliationResponse, error) {
	day, err := time.Parse(time.DateOnly, req.GetValueDate())
	if req.GetPartnerId() == "" || err != nil {
		return nil, status.Error(codes.InvalidArgument, "partner_id and value_date (YYYY-MM-DD) are required")
	}
	run, _, err := s.Runner.Run(ctx, req.GetPartnerId(), day)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "reconcile: %v", err)
	}
	return &reconciliationv1.RunReconciliationResponse{Run: toRun(run)}, nil
}

// GetRun implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) GetRun(ctx context.Context, req *reconciliationv1.GetRunRequest) (*reconciliationv1.GetRunResponse, error) {
	run, items, err := s.Store.GetRun(ctx, req.GetRunId())
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "run not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get run: %v", err)
	}
	return &reconciliationv1.GetRunResponse{Run: toRun(run), Items: toItems(items)}, nil
}

// ListExceptions implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) ListExceptions(ctx context.Context, req *reconciliationv1.ListExceptionsRequest) (*reconciliationv1.ListExceptionsResponse, error) {
	items, err := s.Store.OpenExceptions(ctx, req.GetPartnerId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list exceptions: %v", err)
	}
	return &reconciliationv1.ListExceptionsResponse{Items: toItems(items)}, nil
}

// ResolveException implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) ResolveException(ctx context.Context, req *reconciliationv1.ResolveExceptionRequest) (*reconciliationv1.ResolveExceptionResponse, error) {
	actor, note := strings.TrimSpace(req.GetActor()), strings.TrimSpace(req.GetNote())
	if actor == "" || note == "" || utf8.RuneCountInString(note) > 2000 {
		return nil, status.Error(codes.InvalidArgument, "actor and a note (up to 2000 characters) are required")
	}
	switch err := s.Store.Resolve(ctx, req.GetItemId(), actor, note); {
	case errors.Is(err, postgres.ErrNotFound):
		return nil, status.Error(codes.NotFound, "item not found")
	case errors.Is(err, postgres.ErrNotABreak), errors.Is(err, postgres.ErrNotCurrent):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "resolve: %v", err)
	}
	return &reconciliationv1.ResolveExceptionResponse{}, nil
}

func toRun(r postgres.Run) *reconciliationv1.Run {
	return &reconciliationv1.Run{
		RunId: r.ID, PartnerId: r.PartnerID, ValueDate: r.ValueDate.Format(time.DateOnly), StartedAtUnix: r.StartedAt.Unix(),
		Matched: int32(r.Summary.Matched), Pending: int32(r.Summary.Pending), Breaks: int32(r.Summary.Breaks), // #nosec G115 -- counts of one day's payouts
		MatchRate: r.MatchRate, Simulated: r.Simulated, StatementSha256: r.StatementSHA256,
	}
}

var statusToProto = map[recon.Status]reconciliationv1.ItemStatus{
	recon.Matched: reconciliationv1.ItemStatus_ITEM_STATUS_MATCHED,
	recon.Pending: reconciliationv1.ItemStatus_ITEM_STATUS_PENDING,
	recon.Break:   reconciliationv1.ItemStatus_ITEM_STATUS_BREAK,
}

var reasonToProto = map[recon.Reason]reconciliationv1.BreakReason{
	recon.AmountMismatch:       reconciliationv1.BreakReason_BREAK_REASON_AMOUNT_MISMATCH,
	recon.NotOnStatement:       reconciliationv1.BreakReason_BREAK_REASON_NOT_ON_STATEMENT,
	recon.NotBooked:            reconciliationv1.BreakReason_BREAK_REASON_NOT_BOOKED,
	recon.UnexpectedOnStmt:     reconciliationv1.BreakReason_BREAK_REASON_UNEXPECTED_ON_STATEMENT,
	recon.DuplicateOnStatement: reconciliationv1.BreakReason_BREAK_REASON_DUPLICATE_ON_STATEMENT,
}

func toItems(items []postgres.StoredItem) []*reconciliationv1.Item {
	out := make([]*reconciliationv1.Item, len(items))
	for i, it := range items {
		out[i] = &reconciliationv1.Item{
			ItemId: it.ID, RunId: it.RunID, PartnerId: it.PartnerID, ValueDate: it.ValueDate.Format(time.DateOnly),
			TransferId: it.TransferID, Status: statusToProto[it.Status], BreakReason: reasonToProto[it.Reason],
			MatchedBy: it.MatchedBy, Detail: it.Detail, Resolved: it.Resolved,
			StatementAmount: money(it.Statement), InstructedAmount: money(it.Instructed), BookedAmount: money(it.Booked),
		}
	}
	return out
}

func money(m *recon.Money) *commonv1.Money {
	if m == nil {
		return nil
	}
	return &commonv1.Money{MinorUnits: m.Minor, CurrencyCode: m.Currency}
}
