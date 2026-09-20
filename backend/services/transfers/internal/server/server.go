// Package server implements transfersv1.TransfersServiceServer as a
// thin adapter over the Temporal transfer saga — see internal/saga.
// This service never implements money-movement logic itself; it only
// starts, queries, and streams the status of a saga workflow
// execution.
package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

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
	if req.GetIdempotencyKey() == "" {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key is required")
	}

	workflowID := workflowIDFor(req.GetIdempotencyKey())
	input := saga.Input{
		TransferID:     workflowID,
		IdempotencyKey: req.GetIdempotencyKey(),
		QuoteID:        req.GetQuoteId(),
		RecipientID:    req.GetRecipientId(),
		Purpose:        req.GetPurpose(),
		UserID:         senderID(ctx),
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
	if req.GetTransferId() == "" {
		return nil, status.Error(codes.InvalidArgument, "transfer_id is required")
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
	if req.GetTransferId() == "" {
		return status.Error(codes.InvalidArgument, "transfer_id is required")
	}

	ctx := stream.Context()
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
		return nil, status.Errorf(codes.NotFound, "transfer %s not found: %v", workflowID, err)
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
	}, nil
}

// DemoUserID is the sender used when a request carries no x-user-id
// metadata. Until identity-auth issues real sessions (GitHub issue
// #14) there is no authenticated caller to take the sender from.
const DemoUserID = "demo-user"

func senderID(ctx context.Context) string {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && v[0] != "" {
			return v[0]
		}
	}
	return DemoUserID
}

func workflowIDFor(idempotencyKey string) string {
	return fmt.Sprintf("transfer-%s", idempotencyKey)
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
