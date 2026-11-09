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
}

// New returns a Server backed by the given Temporal client.
func New(temporalClient client.Client) *Server {
	return &Server{Temporal: temporalClient}
}

// CreateTransfer starts a transfer saga workflow. The workflow ID is
// derived from the idempotency key, so a retried CreateTransfer call
// (same key) attaches to the already-running or already-completed
// workflow instead of starting a duplicate transfer.
func (s *Server) CreateTransfer(ctx context.Context, req *transfersv1.CreateTransferRequest) (*transfersv1.CreateTransferResponse, error) {
	uid, err := s.userID(ctx)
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
		RecipientID:    req.GetRecipientId(),
		Purpose:        req.GetPurpose(),
		UserID:         uid,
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
		RecipientId:              state.RecipientID,
		CreatedAt:                state.StartedAt.UTC().Format(time.RFC3339),
	}, nil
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
	default:
		return transfersv1.Status_STATUS_UNSPECIFIED
	}
}
