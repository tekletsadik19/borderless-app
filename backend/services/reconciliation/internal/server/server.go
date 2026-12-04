// Package server is the internal gRPC surface of reconciliation/v1, used
// by the back office. It is never exposed to the apps.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/recon"
	"github.com/borderless/backend/services/reconciliation/internal/runner"
	"github.com/borderless/backend/services/reconciliation/internal/safeguarding"
)

// Server implements reconciliationv1.ReconciliationServiceServer.
type Server struct {
	reconciliationv1.UnimplementedReconciliationServiceServer
	Runner *runner.Runner
	Store  *postgres.Store
	// Audit must succeed for a staff action (ResolveException) to commit.
	Audit  Auditor
	Logger *slog.Logger
	// Safeguarding runs the daily customer-funds check.
	Safeguarding *safeguarding.Checker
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
	// Fail closed: a staff action that cannot be audited does not happen.
	// The resolution commits only after its audit record is stored.
	var audited *postgres.Resolution
	err := s.Store.Resolve(ctx, req.GetItemId(), actor, note, func(ctx context.Context, r postgres.Resolution) error {
		if err := s.Audit.Record(ctx, resolutionEntry(r, auditv1.Outcome_OUTCOME_SUCCEEDED)); err != nil {
			return fmt.Errorf("%w: %v", errAuditUnavailable, err)
		}
		audited = &r
		return nil
	})
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		return nil, status.Error(codes.NotFound, "item not found")
	case errors.Is(err, postgres.ErrNotABreak), errors.Is(err, postgres.ErrNotCurrent):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, errAuditUnavailable):
		return nil, status.Errorf(codes.Unavailable, "nothing was resolved: %v", err)
	case err != nil:
		if audited != nil {
			// The audit record went in but the resolution did not commit:
			// say so in the log, so the trail does not claim a resolution
			// that never happened.
			if aerr := s.Audit.Record(context.WithoutCancel(ctx), resolutionEntry(*audited, auditv1.Outcome_OUTCOME_FAILED)); aerr != nil {
				s.Logger.Error("audit record of a failed resolution not written", "item_id", audited.ItemID, "resolution_id", audited.ID, "error", aerr)
			}
		}
		return nil, status.Errorf(codes.Internal, "resolve: %v", err)
	}
	return &reconciliationv1.ResolveExceptionResponse{}, nil
}

var errAuditUnavailable = errors.New("audit log unavailable")

// Auditor records audit entries (clients.Audit in production).
type Auditor interface {
	Record(ctx context.Context, e *auditv1.Entry) error
}

// ResolvedAction is the audit action code of a resolved break.
const ResolvedAction = "reconciliation.exception.resolved"

// resolutionEntry is the audit record of a resolution. Every call gets a
// fresh record ID: a retry within one call reuses it (clients.Audit), but
// the success and failure records of one resolution are two records.
func resolutionEntry(r postgres.Resolution, outcome auditv1.Outcome) *auditv1.Entry {
	return &auditv1.Entry{
		RecordId:   uuid.Must(uuid.NewV7()).String(),
		ActorType:  auditv1.ActorType_ACTOR_TYPE_STAFF,
		ActorId:    r.Actor,
		Action:     ResolvedAction,
		TargetType: "reconciliation_item",
		TargetId:   r.ItemID,
		Reason:     r.Note,
		Simulated:  r.Simulated,
		Outcome:    outcome,
		Details: map[string]string{
			"resolution_id": r.ID, "run_id": r.RunID, "partner_id": r.PartnerID, "transfer_id": r.TransferID,
		},
	}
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

// maxStatementBytes bounds an uploaded bank statement.
const maxStatementBytes = 20 << 20

// IngestSafeguardingStatement implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) IngestSafeguardingStatement(ctx context.Context, req *reconciliationv1.IngestSafeguardingStatementRequest) (*reconciliationv1.IngestSafeguardingStatementResponse, error) {
	if len(req.GetRaw()) == 0 || len(req.GetRaw()) > maxStatementBytes {
		return nil, status.Error(codes.InvalidArgument, "raw statement is required (up to 20 MiB)")
	}
	if ct := req.GetContentType(); ct != "application/xml" && ct != "text/xml" {
		return nil, status.Error(codes.InvalidArgument, "only camt.053 XML (application/xml) is supported")
	}
	balances, err := safeguarding.ParseCamt053(req.GetRaw())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, digest, dup, err := s.Store.IngestStatement(ctx, req.GetRaw(), req.GetContentType(), balances)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "store statement: %v", err)
	}
	out := make([]*reconciliationv1.SafeguardingBalance, len(balances))
	for i, b := range balances {
		out[i] = &reconciliationv1.SafeguardingBalance{
			AccountIban: b.IBAN, ValueDate: b.ValueDate.Format(time.DateOnly),
			ClosingBalance: &commonv1.Money{CurrencyCode: b.Currency, MinorUnits: b.Minor},
		}
	}
	return &reconciliationv1.IngestSafeguardingStatementResponse{StatementId: id, Sha256: digest, Duplicate: dup, Balances: out}, nil
}

var safeguardingOutcomes = map[safeguarding.Outcome]reconciliationv1.SafeguardingOutcome{
	safeguarding.OK:          reconciliationv1.SafeguardingOutcome_SAFEGUARDING_OUTCOME_OK,
	safeguarding.Shortfall:   reconciliationv1.SafeguardingOutcome_SAFEGUARDING_OUTCOME_SHORTFALL,
	safeguarding.Excess:      reconciliationv1.SafeguardingOutcome_SAFEGUARDING_OUTCOME_EXCESS,
	safeguarding.NoStatement: reconciliationv1.SafeguardingOutcome_SAFEGUARDING_OUTCOME_NO_STATEMENT,
}

// RunSafeguardingCheck implements reconciliationv1.ReconciliationServiceServer.
func (s *Server) RunSafeguardingCheck(ctx context.Context, req *reconciliationv1.RunSafeguardingCheckRequest) (*reconciliationv1.RunSafeguardingCheckResponse, error) {
	day, err := time.Parse(time.DateOnly, req.GetValueDate())
	if err != nil || req.GetCurrency() == "" {
		return nil, status.Error(codes.InvalidArgument, "value_date (YYYY-MM-DD) and currency are required")
	}
	if s.Safeguarding == nil {
		return nil, status.Error(codes.Unimplemented, "safeguarding is not configured")
	}
	r, err := s.Safeguarding.Check(ctx, day, req.GetCurrency())
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "safeguarding check: %v", err)
	}
	c := &reconciliationv1.SafeguardingCheck{
		CheckId: r.ID, ValueDate: r.ValueDate.Format(time.DateOnly), Currency: r.Currency,
		Outcome:       safeguardingOutcomes[r.Outcome],
		Required:      &commonv1.Money{CurrencyCode: r.Currency, MinorUnits: r.Required},
		StatementId:   r.StatementID,
		CheckedAtUnix: r.CheckedAt.Unix(),
	}
	if r.Held != nil {
		c.Held = &commonv1.Money{CurrencyCode: r.Currency, MinorUnits: *r.Held}
		c.Difference = &commonv1.Money{CurrencyCode: r.Currency, MinorUnits: *r.Held - r.Required}
	}
	return &reconciliationv1.RunSafeguardingCheckResponse{Check: c}, nil
}
