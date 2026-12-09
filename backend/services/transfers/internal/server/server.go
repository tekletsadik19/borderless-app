// Package server implements transfersv1.TransfersServiceServer as a
// thin adapter over the Temporal transfer saga — see internal/saga.
// This service never implements money-movement logic itself; it only
// starts, queries, and streams the status of a saga workflow
// execution.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/transfers/internal/saga"
	"github.com/borderless/backend/services/transfers/internal/stuck"
)

// TaskQueue is the Temporal task queue this service's worker polls and
// this server starts workflows on — the two must always agree, so it
// is a single exported constant rather than a string duplicated in
// main.go and here.
const TaskQueue = "transfers"

// pollInterval governs how often StreamTransferStatus re-queries the
// workflow. Polling, not a Temporal Update-with-push, is the
// intentionally simple choice for this skeleton — see the type doc.
const pollInterval = 1 * time.Second

// Server implements transfersv1.TransfersServiceServer.
//
// StreamTransferStatus polls QueryWorkflow on an interval rather than
// subscribing to workflow updates — the simplest thing that correctly
// backs a live tracker for a Phase 1 skeleton. Revisit if 1s latency
// on status changes ever matters more than the extra moving parts a
// push-based approach would add.
type Server struct {
	transfersv1.UnimplementedTransfersServiceServer

	Temporal client.Client
	// AllowDemoUser makes a request with no x-user-id act as "demo-user".
	// Local development only; off, such a request is Unauthenticated.
	AllowDemoUser bool

	// Recipients resolves the saved recipient a transfer pays. When it is
	// nil, CreateTransfer refuses every transfer unless
	// AllowRawRecipients is set: the server must never pay an account the
	// sender did not save and confirm.
	Recipients RecipientResolver
	// AllowRawRecipients accepts recipient_id as "<partner>:<account>"
	// when Recipients is nil. Local development and old demos only.
	AllowRawRecipients bool

	// Stuck serves ListStuckTransfers (staff only); nil answers Unimplemented.
	Stuck StuckLister
}

// StuckLister is the stuck-transfer watchdog (internal/stuck).
type StuckLister interface {
	Latest() []stuck.Stuck
}

// ResolvedRecipient is a saved recipient as the payout step needs it.
type ResolvedRecipient struct {
	ID         string
	PartnerID  string // payout partner, e.g. "telebirr"
	AccountRef string // normalized account the partner pays
	Name       string // the partner's name on record, confirmed by the sender
}

// RecipientResolver looks up one of a sender's saved recipients.
type RecipientResolver interface {
	// Resolve returns ErrRecipientNotFound for another sender's, a removed
	// or an unknown recipient, and ErrRecipientsUnavailable when the
	// recipients service cannot be reached.
	Resolve(ctx context.Context, userID, recipientID string) (ResolvedRecipient, error)
}

// RecipientVerifier is an optional stronger boundary used by the production
// recipients client. It re-checks the partner's current name before payment.
type RecipientVerifier interface {
	Verify(ctx context.Context, userID, recipientID string) error
}

// Resolver errors.
var (
	ErrRecipientNotFound     = errors.New("recipient not found")
	ErrRecipientsUnavailable = errors.New("recipients service unavailable")
)

// New returns a Server backed by the given Temporal client.
func New(temporalClient client.Client) *Server {
	return &Server{Temporal: temporalClient}
}

// CreateTransfer starts a transfer saga workflow. The workflow ID is
// derived from the idempotency key, so a retried CreateTransfer call
// (same key) attaches to the already-running or already-completed
// workflow instead of starting a duplicate transfer.
func (s *Server) CreateTransfer(ctx context.Context, req *transfersv1.CreateTransferRequest) (*transfersv1.CreateTransferResponse, error) {
	uid, deviceID, sessionID, err := s.identityContext(ctx)
	if err != nil {
		return nil, err
	}
	if !validKey.MatchString(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key must be 1-64 letters, digits, '-' or '_'")
	}
	if req.GetQuoteId() == "" || req.GetRecipientId() == "" {
		return nil, status.Error(codes.InvalidArgument, "quote_id and recipient_id are required")
	}

	workflowID := workflowIDFor(uid, req.GetIdempotencyKey())
	input := saga.Input{
		TransferID:     workflowID,
		IdempotencyKey: req.GetIdempotencyKey(),
		QuoteID:        req.GetQuoteId(),
		Purpose:        req.GetPurpose(),
		UserID:         uid,
		DeviceID:       deviceID,
		SessionID:      sessionID,
	}
	if err := s.resolveRecipient(ctx, uid, req.GetRecipientId(), &input); err != nil {
		// A retry of a transfer that already started must still read it
		// back, even if the recipient has since been removed.
		if existing, qerr := s.queryTransfer(ctx, workflowID); qerr == nil {
			return &transfersv1.CreateTransferResponse{Transfer: existing}, nil
		}
		return nil, err
	}

	run, err := s.Temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        workflowID,
		TaskQueue: TaskQueue,
		// REJECT_DUPLICATE, not the default ALLOW_DUPLICATE: an
		// idempotency key must never be reusable to start a second,
		// independent transfer, even after the first one has already
		// completed — a late-arriving retry of a finished transfer
		// must read back the original result, not move money twice.
		WorkflowIDReusePolicy:    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowExecutionTimeout: 24 * time.Hour,
	}, saga.TransferWorkflow, input)

	var alreadyStarted *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &alreadyStarted) {
		// The exact retry this idempotency key exists to make safe:
		// attach to the existing execution instead of erroring.
		run = s.Temporal.GetWorkflow(ctx, workflowID, "")
	} else if err != nil {
		return nil, status.Errorf(codes.Internal, "start transfer workflow: %v", err)
	}

	transfer, err := s.queryTransfer(ctx, run.GetID())
	if err != nil {
		return nil, err
	}
	return &transfersv1.CreateTransferResponse{Transfer: transfer}, nil
}

func (s *Server) identityContext(ctx context.Context) (userID, deviceID, sessionID string, err error) {
	userID, err = s.userID(ctx)
	if err != nil {
		return "", "", "", err
	}
	md, _ := metadata.FromIncomingContext(ctx)
	if values := md.Get("x-device-id"); len(values) > 0 {
		deviceID = strings.TrimSpace(values[0])
	}
	if values := md.Get("x-session-id"); len(values) > 0 {
		sessionID = strings.TrimSpace(values[0])
	}
	return userID, deviceID, sessionID, nil
}

// GetTransfer returns a point-in-time snapshot of the transfer's status.
func (s *Server) GetTransfer(ctx context.Context, req *transfersv1.GetTransferRequest) (*transfersv1.GetTransferResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := ownedBy(uid, req.GetTransferId()); err != nil {
		return nil, err
	}

	transfer, err := s.queryTransfer(ctx, req.GetTransferId())
	if err != nil {
		return nil, err
	}

	return &transfersv1.GetTransferResponse{Transfer: transfer}, nil
}

// StreamTransferStatus pushes the transfer's status every time it
// changes until it reaches a terminal state or the client disconnects.
func (s *Server) StreamTransferStatus(req *transfersv1.StreamTransferStatusRequest, stream transfersv1.TransfersService_StreamTransferStatusServer) error {
	ctx := stream.Context()
	uid, err := s.userID(ctx)
	if err != nil {
		return err
	}
	if err := ownedBy(uid, req.GetTransferId()); err != nil {
		return err
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	var lastStatus transfersv1.Status

	for {
		transfer, err := s.queryTransfer(ctx, req.GetTransferId())
		if err != nil {
			return err
		}

		if transfer.GetStatus() != lastStatus {
			if err := stream.Send(&transfersv1.StreamTransferStatusResponse{Transfer: transfer}); err != nil {
				return err
			}
			lastStatus = transfer.GetStatus()
		}

		if isTerminal(transfer.GetStatus()) {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (s *Server) queryTransfer(ctx context.Context, workflowID string) (*transfersv1.Transfer, error) {
	value, err := s.Temporal.QueryWorkflow(ctx, workflowID, "", saga.QueryGetState)
	if err != nil {
		return nil, status.Error(codes.NotFound, "transfer not found")
	}

	var state saga.State
	if err := value.Get(&state); err != nil {
		return nil, status.Errorf(codes.Internal, "decode transfer state: %v", err)
	}

	return &transfersv1.Transfer{
		TransferId:               workflowID,
		Status:                   toProtoStatus(state.Status),
		PlainLanguageStatus:      state.PlainLanguageStatus,
		PlainLanguageDetail:      state.PlainLanguageDetail,
		HumanEscalationAvailable: state.HumanEscalationAvailable,
		SendAmount:               toMoney(state.Send),
		ReceiveAmount:            toMoney(state.Receive),
		RecipientId:              recipientIDOf(state),
		CreatedAt:                state.StartedAt.UTC().Format(time.RFC3339),
	}, nil
}

// settleWait is how long CancelTransfer and RequestRefund wait for the saga to
// finish giving the money back before answering with where it has got to.
const settleWait = 10 * time.Second

// CancelTransfer stops a transfer that has not started paying the recipient.
// cancelled=false with a reason means it was too late (or already over).
func (s *Server) CancelTransfer(ctx context.Context, req *transfersv1.CancelTransferRequest) (*transfersv1.CancelTransferResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := ownedBy(uid, req.GetTransferId()); err != nil {
		return nil, err
	}
	accepted, reason, err := s.requestCancel(ctx, req.GetTransferId(), "cancelled by the sender")
	if err != nil {
		return nil, err
	}
	return &transfersv1.CancelTransferResponse{Cancelled: accepted, Reason: reason}, nil
}

// RequestRefund stops a transfer whose money has been taken but not yet paid
// out, and returns the money. It answers with the transfer once it has ended.
func (s *Server) RequestRefund(ctx context.Context, req *transfersv1.RequestRefundRequest) (*transfersv1.RequestRefundResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := ownedBy(uid, req.GetTransferId()); err != nil {
		return nil, err
	}
	accepted, reason, err := s.requestCancel(ctx, req.GetTransferId(), "refund requested: "+req.GetReason())
	if err != nil {
		return nil, err
	}
	if !accepted {
		return nil, status.Errorf(codes.FailedPrecondition, "this transfer can no longer be refunded (%s)", reason)
	}
	transfer, err := s.queryTransfer(ctx, req.GetTransferId())
	if err != nil {
		return nil, err
	}
	return &transfersv1.RequestRefundResponse{Transfer: transfer}, nil
}

// requestCancel asks the saga to stop and waits (briefly) for it to finish.
// A transfer that already ended as cancelled or refunded counts as accepted,
// so a repeated tap is harmless; any other ended transfer is too late.
func (s *Server) requestCancel(ctx context.Context, transferID, reason string) (accepted bool, refusal string, err error) {
	current, err := s.queryTransfer(ctx, transferID)
	if err != nil {
		return false, "", err
	}
	switch current.GetStatus() {
	case transfersv1.Status_STATUS_CANCELLED, transfersv1.Status_STATUS_REFUNDED:
		return true, "", nil
	case transfersv1.Status_STATUS_COMPLETED, transfersv1.Status_STATUS_FAILED:
		return false, "FINISHED", nil
	}

	handle, err := s.Temporal.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
		WorkflowID:   transferID,
		UpdateName:   saga.UpdateCancel,
		WaitForStage: client.WorkflowUpdateStageCompleted,
		Args:         []any{reason},
	})
	if err != nil {
		var notFound *serviceerror.NotFound
		if errors.As(err, &notFound) { // it ended between the lookup and the update
			return false, "FINISHED", nil
		}
		return false, "", status.Error(codes.Unavailable, "could not reach the transfer, try again")
	}
	var result saga.CancelResult
	if err := handle.Get(ctx, &result); err != nil {
		return false, "", status.Error(codes.Unavailable, "could not reach the transfer, try again")
	}
	if !result.Accepted {
		return false, result.Reason, nil
	}

	// The money is returned by the saga a moment later: wait for the end.
	waitCtx, cancel := context.WithTimeout(ctx, settleWait)
	defer cancel()
	for waitCtx.Err() == nil {
		if t, err := s.queryTransfer(waitCtx, transferID); err == nil && isTerminal(t.GetStatus()) {
			break
		}
		select {
		case <-waitCtx.Done():
		case <-time.After(200 * time.Millisecond):
		}
	}
	return true, "", nil
}

// ListTransfers returns the caller's transfers, newest first.
func (s *Server) ListTransfers(ctx context.Context, req *transfersv1.ListTransfersRequest) (*transfersv1.ListTransfersResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	size := req.GetPage().GetPageSize()
	if size <= 0 || size > maxPage {
		size = maxPage
	}
	res, err := s.Temporal.ListWorkflow(ctx, &workflowservice.ListWorkflowExecutionsRequest{
		Query:         fmt.Sprintf("WorkflowId STARTS_WITH %q", workflowPrefix(uid)),
		PageSize:      size,
		NextPageToken: []byte(req.GetPage().GetPageToken()),
	})
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "list transfers: %v", err)
	}
	out := &transfersv1.ListTransfersResponse{Page: &commonv1.PageResponse{NextPageToken: string(res.GetNextPageToken())}}
	for _, e := range res.GetExecutions() {
		t, err := s.queryTransfer(ctx, e.GetExecution().GetWorkflowId())
		if err != nil {
			continue // a row that can't be read right now is left out, not fatal
		}
		out.Transfers = append(out.Transfers, t)
	}
	return out, nil
}

// maxPage bounds one page of ListTransfers; each row costs a workflow query.
const maxPage = 50

// validKey is what an idempotency key may look like. It becomes part of a
// Temporal workflow ID, so it is kept short and plain.
var validKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// DemoUserID is the sender used when AllowDemoUser is set and a request
// carries no x-user-id: local development only.
const DemoUserID = "demo-user"

// userID is the caller, as set by the authenticated front (which discards
// anything the client sent) or by a trusted internal caller.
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

func toMoney(m saga.Money) *commonv1.Money {
	if m.Currency == "" {
		return nil
	}
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}

// workflowPrefix is the start of every transfer ID of one user. The user is
// hashed, so an ID never carries an account ID and can't be guessed from one.
func workflowPrefix(userID string) string {
	sum := sha256.Sum256([]byte(userID))
	return "transfer-" + hex.EncodeToString(sum[:8]) + "-"
}

// workflowIDFor scopes an idempotency key to its user: two people reusing
// the same key get two different transfers, never each other's.
func workflowIDFor(userID, idempotencyKey string) string {
	return workflowPrefix(userID) + idempotencyKey
}

// ownedBy refuses a transfer that isn't the caller's. It answers NotFound,
// the same as for a transfer that doesn't exist, so IDs can't be probed.
func ownedBy(userID, transferID string) error {
	if !strings.HasPrefix(transferID, workflowPrefix(userID)) {
		return status.Error(codes.NotFound, "transfer not found")
	}
	return nil
}

func isTerminal(s transfersv1.Status) bool {
	switch s {
	case transfersv1.Status_STATUS_COMPLETED, transfersv1.Status_STATUS_FAILED,
		transfersv1.Status_STATUS_CANCELLED, transfersv1.Status_STATUS_REFUNDED:
		return true
	default:
		return false
	}
}

func toProtoStatus(s saga.Status) transfersv1.Status {
	switch s {
	case saga.StatusQuoteReserved:
		return transfersv1.Status_STATUS_QUOTE_RESERVED
	case saga.StatusComplianceReview:
		return transfersv1.Status_STATUS_COMPLIANCE_REVIEW
	case saga.StatusPayInPending:
		return transfersv1.Status_STATUS_PAY_IN_PENDING
	case saga.StatusPayInSettled:
		return transfersv1.Status_STATUS_PAY_IN_SETTLED
	case saga.StatusPayoutPending:
		return transfersv1.Status_STATUS_PAYOUT_PENDING
	case saga.StatusCompleted:
		return transfersv1.Status_STATUS_COMPLETED
	case saga.StatusFailed:
		return transfersv1.Status_STATUS_FAILED
	case saga.StatusCancelled:
		return transfersv1.Status_STATUS_CANCELLED
	case saga.StatusRefunded:
		return transfersv1.Status_STATUS_REFUNDED
	default:
		return transfersv1.Status_STATUS_UNSPECIFIED
	}
}

// resolveRecipient turns the client's recipient_id into the payout target,
// fail-closed: only a saved, active recipient of this sender is accepted.
func (s *Server) resolveRecipient(ctx context.Context, uid, recipientID string, input *saga.Input) error {
	if s.Recipients == nil {
		if !s.AllowRawRecipients {
			return status.Error(codes.Unavailable, "recipients service not configured")
		}
		partner, ref, ok := strings.Cut(recipientID, ":")
		if !ok || partner == "" || ref == "" {
			return status.Error(codes.InvalidArgument, `recipient_id must be "<partner>:<account>" without a recipients service`)
		}
		input.RecipientID = recipientID
		return nil
	}
	r, err := s.Recipients.Resolve(ctx, uid, recipientID)
	switch {
	case errors.Is(err, ErrRecipientNotFound):
		return status.Error(codes.FailedPrecondition, "recipient_not_found")
	case errors.Is(err, ErrRecipientsUnavailable):
		return status.Error(codes.Unavailable, "recipients service unavailable; try again")
	case err != nil:
		return status.Errorf(codes.Internal, "resolve recipient: %v", err)
	}
	if verifier, ok := s.Recipients.(RecipientVerifier); ok {
		if err := verifier.Verify(ctx, uid, recipientID); err != nil {
			switch {
			case errors.Is(err, ErrRecipientNotFound):
				return status.Error(codes.FailedPrecondition, "recipient_not_found")
			case errors.Is(err, ErrRecipientsUnavailable):
				return status.Error(codes.Unavailable, "recipient verification unavailable; try again")
			default:
				return status.Error(codes.FailedPrecondition, "recipient_name_verification_failed")
			}
		}
	}
	input.RecipientID = r.PartnerID + ":" + r.AccountRef
	input.SavedRecipientID = r.ID
	input.RecipientName = r.Name
	return nil
}

// recipientIDOf is the ID the client knows the recipient by: the saved
// recipient, or the raw target for transfers started without one.
func recipientIDOf(state saga.State) string {
	if state.SavedRecipientID != "" {
		return state.SavedRecipientID
	}
	return state.RecipientID
}

// ListStuckTransfers implements transfersv1.TransfersServiceServer. It is
// staff tooling: the apps never reach it (it is not generated for them), and
// it reads the watchdog's latest scan rather than querying every workflow.
func (s *Server) ListStuckTransfers(_ context.Context, _ *transfersv1.ListStuckTransfersRequest) (*transfersv1.ListStuckTransfersResponse, error) {
	if s.Stuck == nil {
		return nil, status.Error(codes.Unimplemented, "the stuck-transfer watchdog is not running")
	}
	out := &transfersv1.ListStuckTransfersResponse{}
	for _, st := range s.Stuck.Latest() {
		out.Transfers = append(out.Transfers, &transfersv1.StuckTransfer{
			TransferId: st.TransferID, UserId: st.UserID, Status: toProtoStatus(st.Status),
			StuckForSeconds: int64(st.StuckFor.Seconds()), LimitSeconds: int64(st.Limit.Seconds()),
		})
	}
	return out, nil
}
