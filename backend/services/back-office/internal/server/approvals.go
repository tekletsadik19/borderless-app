package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/back-office/internal/approval"
	"github.com/borderless/backend/services/back-office/internal/postgres"
)

// executionTimeout bounds one attempt to carry out an approved action.
// The refund waits for the saga to settle (up to ~10s in transfers).
const executionTimeout = 30 * time.Second

// CreateApproval implements backofficev1.BackOfficeServiceServer.
func (s *Server) CreateApproval(ctx context.Context, req *backofficev1.CreateApprovalRequest) (*backofficev1.CreateApprovalResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	kind, params, err := fromAction(req.GetAction())
	if err != nil {
		return nil, err
	}
	r, err := approval.NewRequest(uuid.Must(uuid.NewV7()).String(), kind, params, req.GetReason(), c.Email, c.Roles, s.now(), s.ApprovalTTL)
	if err != nil {
		return nil, approvalErr(err)
	}
	// Refuse a request that could never be carried out, so a checker is
	// never asked to approve a typo.
	if err := s.precheck(ctx, r); err != nil {
		return nil, err
	}
	e := entry(c, approval.AuditAction(r.Kind, "requested"), r.TargetType, r.TargetID, r.Reason, auditv1.Outcome_OUTCOME_SUCCEEDED, requestDetails(r))
	if err := s.writeAudited(ctx, e, func(hook postgres.Hook) error { return s.Store.CreateRequest(ctx, r, hook) }); err != nil {
		return nil, storeErr(err)
	}
	return &backofficev1.CreateApprovalResponse{Approval: toApproval(approval.State{Request: r}, s.now())}, nil
}

func (s *Server) precheck(ctx context.Context, r approval.Request) error {
	switch r.Kind {
	case approval.RefundTransfer:
		res, err := s.Transfers.GetTransfer(asCustomer(ctx, r.Params.UserID), &transfersv1.GetTransferRequest{TransferId: r.Params.TransferID})
		if err != nil {
			return downstream("transfers", err)
		}
		switch res.GetTransfer().GetStatus() {
		case transfersv1.Status_STATUS_COMPLETED, transfersv1.Status_STATUS_FAILED, transfersv1.Status_STATUS_CANCELLED, transfersv1.Status_STATUS_REFUNDED:
			return status.Errorf(codes.FailedPrecondition, "transfer is %s: it can no longer be refunded", res.GetTransfer().GetStatus())
		}
	case approval.ReleaseHold:
		res, err := s.Compliance.GetHoldStatus(ctx, &compliancev1.GetHoldStatusRequest{HoldId: r.Params.HoldID})
		if err != nil {
			return downstream("compliance", err)
		}
		if res.GetOutcome() != compliancev1.Outcome_OUTCOME_HELD {
			return status.Error(codes.FailedPrecondition, "the hold is not held any more")
		}
	case approval.LimitTierChange:
		res, err := s.Compliance.GetAccountTier(ctx, &compliancev1.GetAccountTierRequest{UserId: r.Params.UserID})
		if err != nil {
			return downstream("compliance", err)
		}
		if res.GetTier() == r.Params.Tier {
			return status.Errorf(codes.FailedPrecondition, "the account is already on the %s tier", res.GetTier())
		}
	case approval.UnfreezeAccount:
		res, err := s.Identity.GetAccount(ctx, &identityadminv1.GetAccountRequest{UserId: r.Params.UserID})
		if err != nil {
			return downstream("identity", err)
		}
		if res.GetStatus() != identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN {
			return status.Error(codes.FailedPrecondition, "the account is not frozen")
		}
	}
	return nil
}

// GetApproval implements backofficev1.BackOfficeServiceServer.
func (s *Server) GetApproval(ctx context.Context, req *backofficev1.GetApprovalRequest) (*backofficev1.GetApprovalResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.load(ctx, req.GetApprovalId())
	if err != nil {
		return nil, err
	}
	s.auditAfter(ctx, entry(c, "backoffice.approval.viewed", "approval", st.ID, "", auditv1.Outcome_OUTCOME_SUCCEEDED, nil))
	return &backofficev1.GetApprovalResponse{Approval: toApproval(st, s.now())}, nil
}

// ListApprovals implements backofficev1.BackOfficeServiceServer.
func (s *Server) ListApprovals(ctx context.Context, req *backofficev1.ListApprovalsRequest) (*backofficev1.ListApprovalsResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	f := postgres.Filter{Limit: int(req.GetLimit())}
	if req.GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_UNSPECIFIED {
		st, ok := statusFromProto[req.GetStatus()]
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "unknown status")
		}
		f.Status = st
	}
	if req.GetKind() != backofficev1.ApprovalKind_APPROVAL_KIND_UNSPECIFIED {
		k, ok := kindFromProto[req.GetKind()]
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "unknown kind")
		}
		f.Kind = k
	}
	now := s.now()
	list, err := s.Store.List(ctx, f, now)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list approvals: %v", err)
	}
	out := &backofficev1.ListApprovalsResponse{}
	for _, st := range list {
		out.Approvals = append(out.Approvals, toApproval(st, now))
	}
	s.auditAfter(ctx, entry(c, "backoffice.approvals.viewed", "approval_queue", "all", "", auditv1.Outcome_OUTCOME_SUCCEEDED,
		map[string]string{"status": string(f.Status), "kind": string(f.Kind), "count": fmt.Sprint(len(list))}))
	return out, nil
}

// ApproveApproval implements backofficev1.BackOfficeServiceServer: the
// decision is stored with its audit record (fail closed), then the
// action is carried out once.
func (s *Server) ApproveApproval(ctx context.Context, req *backofficev1.ApproveApprovalRequest) (*backofficev1.ApproveApprovalResponse, error) {
	st, err := s.decide(ctx, req.GetApprovalId(), approval.OutcomeApproved, req.GetReason())
	if err != nil {
		return nil, err
	}
	c, _ := callerFrom(ctx)
	if !approval.Policy[st.Kind].RecordedOnly {
		st = s.executeLocked(ctx, c, st)
	}
	return &backofficev1.ApproveApprovalResponse{Approval: toApproval(st, s.now())}, nil
}

// RejectApproval implements backofficev1.BackOfficeServiceServer.
func (s *Server) RejectApproval(ctx context.Context, req *backofficev1.RejectApprovalRequest) (*backofficev1.RejectApprovalResponse, error) {
	st, err := s.decide(ctx, req.GetApprovalId(), approval.OutcomeRejected, req.GetReason())
	if err != nil {
		return nil, err
	}
	return &backofficev1.RejectApprovalResponse{Approval: toApproval(st, s.now())}, nil
}

// WithdrawApproval implements backofficev1.BackOfficeServiceServer.
func (s *Server) WithdrawApproval(ctx context.Context, req *backofficev1.WithdrawApprovalRequest) (*backofficev1.WithdrawApprovalResponse, error) {
	st, err := s.decide(ctx, req.GetApprovalId(), approval.OutcomeWithdrawn, req.GetReason())
	if err != nil {
		return nil, err
	}
	return &backofficev1.WithdrawApprovalResponse{Approval: toApproval(st, s.now())}, nil
}

var decisionVerb = map[approval.Outcome]string{
	approval.OutcomeApproved:  "approved",
	approval.OutcomeRejected:  "rejected",
	approval.OutcomeWithdrawn: "withdrawn",
}

func (s *Server) decide(ctx context.Context, id string, outcome approval.Outcome, reason string) (approval.State, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return approval.State{}, err
	}
	st, err := s.load(ctx, id)
	if err != nil {
		return approval.State{}, err
	}
	d, err := approval.Decide(st, outcome, c.Email, c.Roles, reason, s.now())
	if err != nil {
		return approval.State{}, approvalErr(err)
	}
	details := requestDetails(st.Request)
	details["maker"] = st.Maker
	e := entry(c, approval.AuditAction(st.Kind, decisionVerb[outcome]), st.TargetType, st.TargetID, d.Reason, auditv1.Outcome_OUTCOME_SUCCEEDED, details)
	if err := s.writeAudited(ctx, e, func(hook postgres.Hook) error { return s.Store.Decide(ctx, d, hook) }); err != nil {
		return approval.State{}, storeErr(err)
	}
	st.Decision = &d
	return st, nil
}

// RetryApprovalExecution implements backofficev1.BackOfficeServiceServer.
func (s *Server) RetryApprovalExecution(ctx context.Context, req *backofficev1.RetryApprovalExecutionRequest) (*backofficev1.RetryApprovalExecutionResponse, error) {
	c, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.load(ctx, req.GetApprovalId())
	if err != nil {
		return nil, err
	}
	if err := approval.CanRetry(st, c.Email, c.Roles, s.now()); err != nil {
		return nil, approvalErr(err)
	}
	if err := s.auditFirst(ctx, entry(c, approval.AuditAction(st.Kind, "execution_retried"), st.TargetType, st.TargetID, "", auditv1.Outcome_OUTCOME_SUCCEEDED, requestDetails(st.Request))); err != nil {
		return nil, err
	}
	st = s.executeLocked(ctx, c, st)
	return &backofficev1.RetryApprovalExecutionResponse{Approval: toApproval(st, s.now())}, nil
}

// executeLocked carries out an approved request at most once at a time
// across replicas, re-reading its state under the lock so an attempt that
// already succeeded is never repeated. The downstream calls are
// idempotent as well (a refunded transfer, a released hold, an active
// account all answer "done"), so even a crash between the call and
// recording its outcome cannot make the action happen twice.
func (s *Server) executeLocked(ctx context.Context, c Caller, st approval.State) approval.State {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), executionTimeout)
	defer cancel()
	err := s.Store.WithExecutionLock(ctx, st.ID, func(ctx context.Context) error {
		fresh, err := s.Store.Get(ctx, st.ID)
		if err != nil {
			return err
		}
		st = fresh
		if st.Succeeded {
			return nil
		}
		detail, execErr := s.execute(withRequestID(ctx, st.ID), c, st)
		e := approval.Execution{
			ID: uuid.Must(uuid.NewV7()).String(), RequestID: st.ID, Outcome: approval.ExecSucceeded,
			Detail: detail, ExecutedBy: c.Email, ExecutedAt: s.now(),
		}
		outcome := auditv1.Outcome_OUTCOME_SUCCEEDED
		if execErr != nil {
			e.Outcome, e.Detail, outcome = approval.ExecFailed, execErr.Error(), auditv1.Outcome_OUTCOME_FAILED
		}
		details := requestDetails(st.Request)
		details["execution_id"] = e.ID
		s.auditAfter(ctx, entry(c, approval.AuditAction(st.Kind, "executed"), st.TargetType, st.TargetID, e.Detail, outcome, details))
		if _, err := s.Store.RecordExecution(ctx, e); err != nil {
			// The action's outcome is in the audit log and this log line;
			// the request shows NOT_STARTED and a retry is a no-op downstream.
			s.Logger.Error("execution outcome not stored", "approval_id", st.ID, "outcome", e.Outcome, "error", err)
			return nil
		}
		st.LastExecution = &e
		st.Succeeded = st.Succeeded || e.Outcome == approval.ExecSucceeded
		return nil
	})
	if err != nil {
		s.Logger.Warn("approval not executed now", "approval_id", st.ID, "error", err)
	}
	return st
}

// execute calls the owning service. It returns a short description of
// what happened, or why it did not.
func (s *Server) execute(ctx context.Context, c Caller, st approval.State) (string, error) {
	p := st.Params
	switch st.Kind {
	case approval.RefundTransfer:
		res, err := s.Transfers.RequestRefund(asCustomer(ctx, p.UserID), &transfersv1.RequestRefundRequest{
			TransferId: p.TransferID, Reason: "back-office approval " + st.ID,
		})
		if err != nil {
			return "", fmt.Errorf("transfers: %s", status.Convert(err).Message())
		}
		return "transfer " + res.GetTransfer().GetStatus().String(), nil
	case approval.ReleaseHold:
		_, err := s.Compliance.ClearHold(ctx, &compliancev1.ClearHoldRequest{
			HoldId: p.HoldID, ClearedBy: fmt.Sprintf("%s (back-office approval %s, maker %s)", c.Email, st.ID, st.Maker),
		})
		if status.Code(err) == codes.FailedPrecondition {
			// Already released (by an earlier attempt or by anyone else):
			// the outcome the approval asked for holds.
			res, gerr := s.Compliance.GetHoldStatus(ctx, &compliancev1.GetHoldStatusRequest{HoldId: p.HoldID})
			if gerr == nil && res.GetOutcome() == compliancev1.Outcome_OUTCOME_APPROVED {
				return "hold already released", nil
			}
		}
		if err != nil {
			return "", fmt.Errorf("compliance: %s", status.Convert(err).Message())
		}
		return "hold released", nil
	case approval.LimitTierChange:
		res, err := s.Compliance.SetAccountTier(ctx, &compliancev1.SetAccountTierRequest{
			UserId: p.UserID, Tier: p.Tier, SetBy: fmt.Sprintf("%s (back-office approval %s, maker %s)", c.Email, st.ID, st.Maker),
			Reason: st.Reason, RequestId: st.ID,
		})
		if err != nil {
			return "", fmt.Errorf("compliance: %s", status.Convert(err).Message())
		}
		return "tier " + res.GetTier(), nil
	case approval.UnfreezeAccount:
		_, err := s.Identity.AdminUnfreezeAccount(ctx, &identityadminv1.AdminUnfreezeAccountRequest{
			UserId: p.UserID, Reason: st.Reason, Actor: c.Email, RequestId: st.ID,
		})
		if err != nil {
			return "", fmt.Errorf("identity: %s", status.Convert(err).Message())
		}
		return "account active", nil
	}
	return "", fmt.Errorf("nothing to execute for %s", st.Kind)
}

func (s *Server) load(ctx context.Context, id string) (approval.State, error) {
	if _, err := uuid.Parse(id); err != nil {
		return approval.State{}, status.Error(codes.InvalidArgument, "approval_id must be a UUID")
	}
	st, err := s.Store.Get(ctx, id)
	if errors.Is(err, postgres.ErrNotFound) {
		return approval.State{}, status.Error(codes.NotFound, "approval not found")
	}
	if err != nil {
		return approval.State{}, status.Errorf(codes.Internal, "load approval: %v", err)
	}
	return st, nil
}

func requestDetails(r approval.Request) map[string]string {
	d := map[string]string{"approval_id": r.ID, "kind": string(r.Kind)}
	if r.Params.UserID != "" {
		d["user_id"] = r.Params.UserID
	}
	if r.Kind == approval.LedgerAdjustment {
		d["amount_minor"] = fmt.Sprint(r.Params.AmountMinor)
		d["currency"] = r.Params.Currency
		d["direction"] = r.Params.Direction
	}
	return d
}

func approvalErr(err error) error {
	switch {
	case errors.Is(err, approval.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, approval.ErrNotPermitted), errors.Is(err, approval.ErrSelfApproval), errors.Is(err, approval.ErrNotMaker):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, approval.ErrNotPending), errors.Is(err, approval.ErrExpired),
		errors.Is(err, approval.ErrNotApproved), errors.Is(err, approval.ErrAlreadyExecuted):
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	return status.Errorf(codes.Internal, "%v", err)
}

func storeErr(err error) error {
	if _, ok := status.FromError(err); ok {
		return err // already a status (audit unavailable)
	}
	if errors.Is(err, approval.ErrNotPending) || errors.Is(err, approval.ErrExpired) ||
		errors.Is(err, approval.ErrSelfApproval) || errors.Is(err, approval.ErrNotMaker) {
		return approvalErr(err)
	}
	return status.Errorf(codes.Internal, "store: %v", err)
}

var kindToProto = map[approval.Kind]backofficev1.ApprovalKind{
	approval.RefundTransfer:   backofficev1.ApprovalKind_APPROVAL_KIND_REFUND_TRANSFER,
	approval.ReleaseHold:      backofficev1.ApprovalKind_APPROVAL_KIND_RELEASE_HOLD,
	approval.UnfreezeAccount:  backofficev1.ApprovalKind_APPROVAL_KIND_UNFREEZE_ACCOUNT,
	approval.LedgerAdjustment: backofficev1.ApprovalKind_APPROVAL_KIND_LEDGER_ADJUSTMENT,
	approval.LimitTierChange:  backofficev1.ApprovalKind_APPROVAL_KIND_LIMIT_TIER_CHANGE,
}

var kindFromProto = func() map[backofficev1.ApprovalKind]approval.Kind {
	m := map[backofficev1.ApprovalKind]approval.Kind{}
	for k, v := range kindToProto {
		m[v] = k
	}
	return m
}()

var statusToProto = map[approval.Status]backofficev1.ApprovalStatus{
	approval.Pending:   backofficev1.ApprovalStatus_APPROVAL_STATUS_PENDING,
	approval.Approved:  backofficev1.ApprovalStatus_APPROVAL_STATUS_APPROVED,
	approval.Rejected:  backofficev1.ApprovalStatus_APPROVAL_STATUS_REJECTED,
	approval.Withdrawn: backofficev1.ApprovalStatus_APPROVAL_STATUS_WITHDRAWN,
	approval.Expired:   backofficev1.ApprovalStatus_APPROVAL_STATUS_EXPIRED,
}

var statusFromProto = func() map[backofficev1.ApprovalStatus]approval.Status {
	m := map[backofficev1.ApprovalStatus]approval.Status{}
	for k, v := range statusToProto {
		m[v] = k
	}
	return m
}()

func fromAction(a *backofficev1.ApprovalAction) (approval.Kind, approval.Params, error) {
	switch {
	case a.GetRefundTransfer() != nil:
		r := a.GetRefundTransfer()
		return approval.RefundTransfer, approval.Params{UserID: r.GetUserId(), TransferID: r.GetTransferId()}, nil
	case a.GetReleaseHold() != nil:
		return approval.ReleaseHold, approval.Params{HoldID: a.GetReleaseHold().GetHoldId()}, nil
	case a.GetUnfreezeAccount() != nil:
		return approval.UnfreezeAccount, approval.Params{UserID: a.GetUnfreezeAccount().GetUserId()}, nil
	case a.GetLimitTierChange() != nil:
		t := a.GetLimitTierChange()
		return approval.LimitTierChange, approval.Params{UserID: t.GetUserId(), Tier: t.GetTier()}, nil
	case a.GetLedgerAdjustment() != nil:
		l := a.GetLedgerAdjustment()
		dir := map[ledgerv1.Direction]string{ledgerv1.Direction_DIRECTION_DEBIT: "DEBIT", ledgerv1.Direction_DIRECTION_CREDIT: "CREDIT"}[l.GetDirection()]
		return approval.LedgerAdjustment, approval.Params{
			OwnerType: l.GetOwnerType(), OwnerID: l.GetOwnerId(), AccountType: l.GetAccountType(),
			AmountMinor: l.GetAmount().GetMinorUnits(), Currency: l.GetAmount().GetCurrencyCode(), Direction: dir,
		}, nil
	}
	return "", approval.Params{}, status.Error(codes.InvalidArgument, "an action is required")
}

func toAction(kind approval.Kind, p approval.Params) *backofficev1.ApprovalAction {
	switch kind {
	case approval.RefundTransfer:
		return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_RefundTransfer{RefundTransfer: &backofficev1.RefundTransferAction{UserId: p.UserID, TransferId: p.TransferID}}}
	case approval.ReleaseHold:
		return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_ReleaseHold{ReleaseHold: &backofficev1.ReleaseHoldAction{HoldId: p.HoldID}}}
	case approval.UnfreezeAccount:
		return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_UnfreezeAccount{UnfreezeAccount: &backofficev1.UnfreezeAccountAction{UserId: p.UserID}}}
	case approval.LimitTierChange:
		return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_LimitTierChange{LimitTierChange: &backofficev1.LimitTierChangeAction{UserId: p.UserID, Tier: p.Tier}}}
	case approval.LedgerAdjustment:
		dir := map[string]ledgerv1.Direction{"DEBIT": ledgerv1.Direction_DIRECTION_DEBIT, "CREDIT": ledgerv1.Direction_DIRECTION_CREDIT}[p.Direction]
		return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_LedgerAdjustment{LedgerAdjustment: &backofficev1.LedgerAdjustmentAction{
			OwnerType: p.OwnerType, OwnerId: p.OwnerID, AccountType: p.AccountType,
			Amount: &commonv1.Money{MinorUnits: p.AmountMinor, CurrencyCode: p.Currency}, Direction: dir,
		}}}
	}
	return nil
}

func toApproval(st approval.State, now time.Time) *backofficev1.Approval {
	current := st.Status(now)
	a := &backofficev1.Approval{
		ApprovalId: st.ID, Kind: kindToProto[st.Kind], Action: toAction(st.Kind, st.Params), Reason: st.Reason, Maker: st.Maker,
		CreatedAtUnix: st.CreatedAt.Unix(), ExpiresAtUnix: st.ExpiresAt.Unix(), Status: statusToProto[current],
	}
	if d := st.Decision; d != nil {
		a.Checker, a.DecisionReason, a.DecidedAtUnix = d.Checker, d.Reason, d.DecidedAt.Unix()
	}
	if current == approval.Approved {
		switch {
		case approval.Policy[st.Kind].RecordedOnly:
			a.ExecutionStatus = backofficev1.ExecutionStatus_EXECUTION_STATUS_RECORDED_ONLY
		case st.Succeeded:
			a.ExecutionStatus = backofficev1.ExecutionStatus_EXECUTION_STATUS_SUCCEEDED
		case st.LastExecution != nil && st.LastExecution.Outcome == approval.ExecFailed:
			a.ExecutionStatus = backofficev1.ExecutionStatus_EXECUTION_STATUS_FAILED
		default:
			a.ExecutionStatus = backofficev1.ExecutionStatus_EXECUTION_STATUS_NOT_STARTED
		}
	}
	if e := st.LastExecution; e != nil {
		a.ExecutionDetail, a.ExecutedAtUnix = e.Detail, e.ExecutedAt.Unix()
	}
	return a
}
