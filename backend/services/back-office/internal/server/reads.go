package server

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/back-office/internal/postgres"
)

// maxRecipientPages bounds the recipient count's paging (100 a page).
const maxRecipientPages = 20

// GetCustomer implements backofficev1.BackOfficeServiceServer.
func (s *Server) GetCustomer(ctx context.Context, req *backofficev1.GetCustomerRequest) (*backofficev1.GetCustomerResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	acc, err := s.Identity.GetAccount(ctx, &identityadminv1.GetAccountRequest{UserId: req.GetUserId()})
	if err != nil {
		return nil, downstream("identity", err)
	}
	out := &backofficev1.GetCustomerResponse{
		UserId: acc.GetUserId(), Identifier: acc.GetIdentifier(), Status: acc.GetStatus(),
		PreferredLanguage: acc.GetPreferredLanguage(), ActiveDevices: acc.GetActiveDevices(), PinLockedUntil: acc.GetPinLockedUntil(),
	}
	// Balances and recipients are best-effort: support still sees who the
	// customer is when one of those services is down.
	userCtx := asCustomer(ctx, req.GetUserId())
	if bal, err := s.Wallet.GetBalances(userCtx, &walletv1.GetBalancesRequest{}); err != nil {
		s.Logger.Warn("customer lookup: balances unavailable", "error", err)
		out.Unavailable = append(out.Unavailable, "balances")
	} else {
		out.Balances = bal.GetBalances()
	}
	if n, err := s.countRecipients(userCtx); err != nil {
		s.Logger.Warn("customer lookup: recipients unavailable", "error", err)
		out.Unavailable = append(out.Unavailable, "recipients")
	} else {
		out.SavedRecipients = n
	}
	s.auditAfter(ctx, entry(c, "backoffice.customer.viewed", "account", req.GetUserId(), "", auditv1.Outcome_OUTCOME_SUCCEEDED, nil))
	return out, nil
}

func (s *Server) countRecipients(ctx context.Context) (int32, error) {
	var n int32
	token := ""
	for range maxRecipientPages {
		res, err := s.Recipients.ListRecipients(ctx, &recipientsv1.ListRecipientsRequest{Page: &commonv1.PageRequest{PageToken: token, PageSize: 100}})
		if err != nil {
			return 0, err
		}
		n += int32(len(res.GetRecipients())) // #nosec G115 -- one page
		if token = res.GetPage().GetNextPageToken(); token == "" {
			return n, nil
		}
	}
	return n, nil
}

// ListCustomerTransfers implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListCustomerTransfers(ctx context.Context, req *backofficev1.ListCustomerTransfersRequest) (*backofficev1.ListCustomerTransfersResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	res, err := s.Transfers.ListTransfers(asCustomer(ctx, req.GetUserId()), &transfersv1.ListTransfersRequest{Page: req.GetPage()})
	if err != nil {
		return nil, downstream("transfers", err)
	}
	s.auditAfter(ctx, entry(c, "backoffice.customer.transfers.viewed", "account", req.GetUserId(), "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"count": strconv.Itoa(len(res.GetTransfers()))}))
	return &backofficev1.ListCustomerTransfersResponse{Transfers: res.GetTransfers(), Page: res.GetPage()}, nil
}

// GetTransfer implements backofficev1.BackOfficeServiceServer.
func (s *Server) GetTransfer(ctx context.Context, req *backofficev1.GetTransferRequest) (*backofficev1.GetTransferResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	if err := requireID("transfer_id", req.GetTransferId()); err != nil {
		return nil, err
	}
	res, err := s.Transfers.GetTransfer(asCustomer(ctx, req.GetUserId()), &transfersv1.GetTransferRequest{TransferId: req.GetTransferId()})
	if err != nil {
		return nil, downstream("transfers", err)
	}
	s.auditAfter(ctx, entry(c, "backoffice.transfer.viewed", "transfer", req.GetTransferId(), "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"user_id": req.GetUserId()}))
	return &backofficev1.GetTransferResponse{Transfer: res.GetTransfer()}, nil
}

// ListOpenHolds implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListOpenHolds(ctx context.Context, req *backofficev1.ListOpenHoldsRequest) (*backofficev1.ListOpenHoldsResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.Compliance.ListOpenHolds(ctx, &compliancev1.ListOpenHoldsRequest{UserId: req.GetUserId(), Limit: req.GetLimit()})
	if err != nil {
		return nil, downstream("compliance", err)
	}
	targetType, target := "compliance_hold_queue", "all"
	if req.GetUserId() != "" {
		targetType, target = "account", req.GetUserId()
	}
	s.auditAfter(ctx, entry(c, "backoffice.compliance_holds.viewed", targetType, target, "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"count": strconv.Itoa(len(res.GetHolds()))}))
	return &backofficev1.ListOpenHoldsResponse{Holds: res.GetHolds()}, nil
}

// ListStuckTransfers implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListStuckTransfers(ctx context.Context, _ *backofficev1.ListStuckTransfersRequest) (*backofficev1.ListStuckTransfersResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.Transfers.ListStuckTransfers(ctx, &transfersv1.ListStuckTransfersRequest{})
	if err != nil {
		return nil, downstream("transfers", err)
	}
	s.auditAfter(ctx, entry(c, "backoffice.stuck_transfers.viewed", "transfer_queue", "stuck", "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"count": strconv.Itoa(len(res.GetTransfers()))}))
	return &backofficev1.ListStuckTransfersResponse{Transfers: res.GetTransfers()}, nil
}

// ListReconciliationExceptions implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListReconciliationExceptions(ctx context.Context, req *backofficev1.ListReconciliationExceptionsRequest) (*backofficev1.ListReconciliationExceptionsResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.Reconciliation.ListExceptions(ctx, &reconciliationv1.ListExceptionsRequest{PartnerId: req.GetPartnerId()})
	if err != nil {
		return nil, downstream("reconciliation", err)
	}
	target := req.GetPartnerId()
	if target == "" {
		target = "all"
	}
	s.auditAfter(ctx, entry(c, "backoffice.reconciliation_exceptions.viewed", "payout_partner", target, "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"count": strconv.Itoa(len(res.GetItems()))}))
	return &backofficev1.ListReconciliationExceptionsResponse{Items: res.GetItems()}, nil
}

// RunSafeguardingCheck implements backofficev1.BackOfficeServiceServer.
// The check is a comparison of two totals: it changes no customer or
// money state, only records its own result, so it is treated as a read.
func (s *Server) RunSafeguardingCheck(ctx context.Context, req *backofficev1.RunSafeguardingCheckRequest) (*backofficev1.RunSafeguardingCheckResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := time.Parse(time.DateOnly, req.GetValueDate()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "value_date (YYYY-MM-DD) is required")
	}
	if len(req.GetCurrency()) != 3 {
		return nil, status.Error(codes.InvalidArgument, "currency (ISO 4217, e.g. EUR) is required")
	}
	res, err := s.Reconciliation.RunSafeguardingCheck(ctx, &reconciliationv1.RunSafeguardingCheckRequest{ValueDate: req.GetValueDate(), Currency: req.GetCurrency()})
	if err != nil {
		return nil, downstream("reconciliation", err)
	}
	s.auditAfter(ctx, entry(c, "backoffice.safeguarding.check.viewed", "safeguarding_check", req.GetValueDate()+":"+req.GetCurrency(), "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"check_id": res.GetCheck().GetCheckId(), "outcome": res.GetCheck().GetOutcome().String()}))
	return &backofficev1.RunSafeguardingCheckResponse{Check: res.GetCheck()}, nil
}

// AddCustomerNote implements backofficev1.BackOfficeServiceServer.
func (s *Server) AddCustomerNote(ctx context.Context, req *backofficev1.AddCustomerNoteRequest) (*backofficev1.AddCustomerNoteResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	body, err := requireText("body", req.GetBody(), MaxNote)
	if err != nil {
		return nil, err
	}
	n := postgres.Note{ID: uuid.Must(uuid.NewV7()).String(), UserID: req.GetUserId(), Author: c.Email, Body: body, CreatedAt: s.now()}
	// The note's text stays in the back office; the audit record carries
	// its ID only (notes may hold personal data, the audit log must not).
	e := entry(c, "backoffice.customer.note.added", "account", n.UserID, "", auditv1.Outcome_OUTCOME_SUCCEEDED, map[string]string{"note_id": n.ID})
	if err := s.writeAudited(ctx, e, func(hook postgres.Hook) error { return s.Store.AddNote(ctx, n, hook) }); err != nil {
		if status.Code(err) == codes.Unavailable {
			return nil, err
		}
		return nil, status.Errorf(codes.Internal, "add note: %v", err)
	}
	return &backofficev1.AddCustomerNoteResponse{Note: toNote(n)}, nil
}

// ListCustomerNotes implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListCustomerNotes(ctx context.Context, req *backofficev1.ListCustomerNotesRequest) (*backofficev1.ListCustomerNotesResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	notes, err := s.Store.ListNotes(ctx, req.GetUserId(), 200)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list notes: %v", err)
	}
	out := &backofficev1.ListCustomerNotesResponse{}
	for _, n := range notes {
		out.Notes = append(out.Notes, toNote(n))
	}
	s.auditAfter(ctx, entry(c, "backoffice.customer.notes.viewed", "account", req.GetUserId(), "", auditv1.Outcome_OUTCOME_SUCCEEDED, nil))
	return out, nil
}

func toNote(n postgres.Note) *backofficev1.Note {
	return &backofficev1.Note{NoteId: n.ID, UserId: n.UserID, Author: n.Author, Body: n.Body, CreatedAtUnix: n.CreatedAt.Unix()}
}

// FreezeAccount implements backofficev1.BackOfficeServiceServer: a
// single-person safety action. Its intent is audited first (fail
// closed), then identity-auth freezes the account, then the outcome is
// audited.
func (s *Server) FreezeAccount(ctx context.Context, req *backofficev1.FreezeAccountRequest) (*backofficev1.FreezeAccountResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireID("user_id", req.GetUserId()); err != nil {
		return nil, err
	}
	reason, err := requireText("reason", req.GetReason(), 2000)
	if err != nil {
		return nil, err
	}
	requestID := uuid.Must(uuid.NewV7()).String()
	details := map[string]string{"request_id": requestID}
	if err := s.auditFirst(ctx, entry(c, "backoffice.account.freeze.requested", "account", req.GetUserId(), reason, auditv1.Outcome_OUTCOME_SUCCEEDED, details)); err != nil {
		return nil, err
	}
	res, err := s.Identity.AdminFreezeAccount(withRequestID(ctx, requestID), &identityadminv1.AdminFreezeAccountRequest{
		UserId: req.GetUserId(), Reason: reason, Actor: c.Email, RequestId: requestID,
	})
	outcome := auditv1.Outcome_OUTCOME_SUCCEEDED
	if err != nil {
		outcome = auditv1.Outcome_OUTCOME_FAILED
	}
	s.auditAfter(ctx, entry(c, "backoffice.account.freeze.executed", "account", req.GetUserId(), reason, outcome, details))
	if err != nil {
		return nil, downstream("identity", err)
	}
	return &backofficev1.FreezeAccountResponse{Status: res.GetStatus()}, nil
}
