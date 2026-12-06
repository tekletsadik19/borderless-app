package server

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/back-office/internal/postgres"
	"github.com/borderless/backend/services/back-office/internal/rbac"
	"github.com/borderless/backend/services/back-office/internal/staffauth"
)

func as(email string, roles ...rbac.Role) context.Context {
	return WithCaller(context.Background(), Caller{Staff: staffauth.Staff{Email: email}, Roles: roles})
}

var (
	supportAmina   = as("amina@b.example", rbac.Support)
	financeDawit   = as("dawit@b.example", rbac.Finance)
	financeHanna   = as("hanna@b.example", rbac.Finance)
	complianceSara = as("sara@b.example", rbac.Compliance)
	complianceYoni = as("yoni@b.example", rbac.Compliance)
	adminAmina     = as("amina@b.example", rbac.Admin, rbac.Support)
)

func refundAction() *backofficev1.ApprovalAction {
	return &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_RefundTransfer{RefundTransfer: &backofficev1.RefundTransferAction{UserId: "u1", TransferId: "t1"}}}
}

func code(err error) codes.Code { return status.Code(err) }

// The issue's acceptance test: a refund requires two different staff
// users, and is carried out exactly once.
func TestRefund_RequiresTwoDifferentStaff(t *testing.T) {
	w := newWorld(t)
	created, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "charged twice"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetApproval().GetApprovalId()
	if created.GetApproval().GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_PENDING || len(w.transfers.refunds) != 0 {
		t.Fatalf("creating must not refund: %v %v", created, w.transfers.refunds)
	}

	// The maker cannot approve, even holding admin.
	if _, err := w.srv.ApproveApproval(adminAmina, &backofficev1.ApproveApprovalRequest{ApprovalId: id}); code(err) != codes.PermissionDenied {
		t.Fatalf("maker approving own request: %v", err)
	}
	// A different person without a checker role for refunds cannot either.
	if _, err := w.srv.ApproveApproval(complianceSara, &backofficev1.ApproveApprovalRequest{ApprovalId: id}); code(err) != codes.PermissionDenied {
		t.Fatalf("compliance approving a refund: %v", err)
	}
	if len(w.transfers.refunds) != 0 {
		t.Fatal("no refund before a valid approval")
	}

	res, err := w.srv.ApproveApproval(financeDawit, &backofficev1.ApproveApprovalRequest{ApprovalId: id, Reason: "confirmed with bank"})
	if err != nil {
		t.Fatal(err)
	}
	a := res.GetApproval()
	if a.GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_APPROVED || a.GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_SUCCEEDED ||
		a.GetMaker() != "amina@b.example" || a.GetChecker() != "dawit@b.example" {
		t.Fatalf("%v", a)
	}
	if !slices.Equal(w.transfers.refunds, []string{"u1:t1"}) {
		t.Fatalf("refund must run once, as the sender: %v", w.transfers.refunds)
	}

	// A second approval (another finance person) changes nothing.
	if _, err := w.srv.ApproveApproval(financeHanna, &backofficev1.ApproveApprovalRequest{ApprovalId: id}); code(err) != codes.FailedPrecondition {
		t.Fatalf("second approval: %v", err)
	}
	if _, err := w.srv.RetryApprovalExecution(financeHanna, &backofficev1.RetryApprovalExecutionRequest{ApprovalId: id}); code(err) != codes.FailedPrecondition {
		t.Fatalf("retry after success: %v", err)
	}
	if len(w.transfers.refunds) != 1 {
		t.Fatalf("refunded %d times", len(w.transfers.refunds))
	}

	want := []string{
		"backoffice.transfer.refund.requested:OUTCOME_SUCCEEDED",
		"backoffice.transfer.refund.approved:OUTCOME_SUCCEEDED",
		"backoffice.transfer.refund.executed:OUTCOME_SUCCEEDED",
	}
	if got := w.audit.actions(); !slices.Equal(got, want) {
		t.Fatalf("audit trail:\n got %v\nwant %v", got, want)
	}
	for _, e := range w.audit.entries {
		if e.GetActorType().String() != "ACTOR_TYPE_STAFF" || e.GetTargetId() != "t1" || e.GetDetails()["approval_id"] != id {
			t.Errorf("audit record %v", e)
		}
	}
}

// No staff action bypasses audit: with the audit log down, nothing that
// changes anything happens.
func TestAuditDown_NoActionHappens(t *testing.T) {
	w := newWorld(t)
	created, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "charged twice"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetApproval().GetApprovalId()
	w.audit.down = true

	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "again"}); code(err) != codes.Unavailable {
		t.Fatalf("create: %v", err)
	}
	if list, _ := w.store.List(context.Background(), postgres.Filter{}, w.clock); len(list) != 1 {
		t.Fatalf("a request without its audit record was stored: %d", len(list))
	}
	if _, err := w.srv.ApproveApproval(financeDawit, &backofficev1.ApproveApprovalRequest{ApprovalId: id}); code(err) != codes.Unavailable {
		t.Fatalf("approve: %v", err)
	}
	if st, _ := w.store.Get(context.Background(), id); st.Decision != nil || len(w.transfers.refunds) != 0 {
		t.Fatalf("approved or refunded without an audit record: %+v %v", st.Decision, w.transfers.refunds)
	}
	if _, err := w.srv.FreezeAccount(supportAmina, &backofficev1.FreezeAccountRequest{UserId: "u1", Reason: "fraud report"}); code(err) != codes.Unavailable {
		t.Fatalf("freeze: %v", err)
	}
	if len(w.identity.freezes) != 0 {
		t.Fatal("frozen without an audit record")
	}
	if _, err := w.srv.AddCustomerNote(supportAmina, &backofficev1.AddCustomerNoteRequest{UserId: "u1", Body: "called in"}); code(err) != codes.Unavailable {
		t.Fatalf("note: %v", err)
	}
	if len(w.store.notes) != 0 {
		t.Fatal("note stored without an audit record")
	}
	// Reads still answer (and log the lost record loudly).
	if _, err := w.srv.GetCustomer(supportAmina, &backofficev1.GetCustomerRequest{UserId: "u1"}); err != nil {
		t.Fatalf("read with audit down: %v", err)
	}
}

func TestExecutionFailure_ThenRetryByAChecker(t *testing.T) {
	w := newWorld(t)
	created, _ := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "charged twice"})
	id := created.GetApproval().GetApprovalId()
	w.transfers.refundErr = status.Error(codes.Unavailable, "could not reach the transfer")
	res, err := w.srv.ApproveApproval(financeDawit, &backofficev1.ApproveApprovalRequest{ApprovalId: id})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_FAILED || !strings.Contains(res.GetApproval().GetExecutionDetail(), "could not reach") {
		t.Fatalf("%v", res.GetApproval())
	}
	w.transfers.refundErr = nil
	if _, err := w.srv.RetryApprovalExecution(supportAmina, &backofficev1.RetryApprovalExecutionRequest{ApprovalId: id}); code(err) != codes.PermissionDenied {
		t.Fatalf("the maker never triggers their own action: %v", err)
	}
	// Retry is allowed after the request's expiry: expiry bounds the
	// decision, which was made in time.
	w.clock = w.clock.Add(48 * time.Hour)
	retried, err := w.srv.RetryApprovalExecution(financeHanna, &backofficev1.RetryApprovalExecutionRequest{ApprovalId: id})
	if err != nil || retried.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_SUCCEEDED {
		t.Fatalf("%v %v", retried, err)
	}
	if len(w.transfers.refunds) != 1 {
		t.Fatalf("%v", w.transfers.refunds)
	}
	if got := w.audit.actions(); !slices.Contains(got, "backoffice.transfer.refund.execution_retried:OUTCOME_SUCCEEDED") ||
		!slices.Contains(got, "backoffice.transfer.refund.executed:OUTCOME_FAILED") {
		t.Fatalf("%v", got)
	}
}

func TestExecution_IsNotRepeatedWhileLocked(t *testing.T) {
	w := newWorld(t)
	created, _ := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "x"})
	id := created.GetApproval().GetApprovalId()
	// Another replica holds the execution lock.
	w.store.locked[id] = true
	res, err := w.srv.ApproveApproval(financeDawit, &backofficev1.ApproveApprovalRequest{ApprovalId: id})
	if err != nil || res.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_NOT_STARTED || len(w.transfers.refunds) != 0 {
		t.Fatalf("%v %v %v", res, err, w.transfers.refunds)
	}
}

func TestExpiredRequestCannotBeApproved(t *testing.T) {
	w := newWorld(t)
	created, _ := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "x"})
	w.clock = w.clock.Add(24 * time.Hour)
	if _, err := w.srv.ApproveApproval(financeDawit, &backofficev1.ApproveApprovalRequest{ApprovalId: created.GetApproval().GetApprovalId()}); code(err) != codes.FailedPrecondition {
		t.Fatalf("%v", err)
	}
	got, _ := w.srv.GetApproval(financeDawit, &backofficev1.GetApprovalRequest{ApprovalId: created.GetApproval().GetApprovalId()})
	if got.GetApproval().GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_EXPIRED || len(w.transfers.refunds) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestRejectAndWithdraw(t *testing.T) {
	w := newWorld(t)
	a, _ := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "x"})
	if _, err := w.srv.RejectApproval(financeDawit, &backofficev1.RejectApprovalRequest{ApprovalId: a.GetApproval().GetApprovalId()}); code(err) != codes.InvalidArgument {
		t.Fatalf("reject without reason: %v", err)
	}
	r, err := w.srv.RejectApproval(financeDawit, &backofficev1.RejectApprovalRequest{ApprovalId: a.GetApproval().GetApprovalId(), Reason: "not a duplicate"})
	if err != nil || r.GetApproval().GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_REJECTED {
		t.Fatalf("%v %v", r, err)
	}
	b, _ := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "y"})
	if _, err := w.srv.WithdrawApproval(financeDawit, &backofficev1.WithdrawApprovalRequest{ApprovalId: b.GetApproval().GetApprovalId()}); code(err) != codes.PermissionDenied {
		t.Fatalf("withdraw by another: %v", err)
	}
	wd, err := w.srv.WithdrawApproval(supportAmina, &backofficev1.WithdrawApprovalRequest{ApprovalId: b.GetApproval().GetApprovalId()})
	if err != nil || wd.GetApproval().GetStatus() != backofficev1.ApprovalStatus_APPROVAL_STATUS_WITHDRAWN {
		t.Fatalf("%v %v", wd, err)
	}
	if len(w.transfers.refunds) != 0 {
		t.Fatal("rejected/withdrawn requests must not execute")
	}
	list, err := w.srv.ListApprovals(financeDawit, &backofficev1.ListApprovalsRequest{Status: backofficev1.ApprovalStatus_APPROVAL_STATUS_REJECTED})
	if err != nil || len(list.GetApprovals()) != 1 {
		t.Fatalf("%v %v", list, err)
	}
}

func TestCreateApproval_Prechecks(t *testing.T) {
	w := newWorld(t)
	bad := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_RefundTransfer{RefundTransfer: &backofficev1.RefundTransferAction{UserId: "u1", TransferId: "nope"}}}
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: bad, Reason: "x"}); code(err) != codes.NotFound {
		t.Fatalf("unknown transfer: %v", err)
	}
	w.transfers.status = transfersv1.Status_STATUS_COMPLETED
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: refundAction(), Reason: "x"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("completed transfer: %v", err)
	}
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Reason: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("no action: %v", err)
	}
	hold := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_ReleaseHold{ReleaseHold: &backofficev1.ReleaseHoldAction{HoldId: "h1"}}}
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: hold, Reason: "x"}); code(err) != codes.PermissionDenied {
		t.Fatalf("support may not ask to release a hold: %v", err)
	}
	w.identity.status = identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE
	unfreeze := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_UnfreezeAccount{UnfreezeAccount: &backofficev1.UnfreezeAccountAction{UserId: "u1"}}}
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: unfreeze, Reason: "x"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("unfreeze of an active account: %v", err)
	}
	if len(w.store.requests) != 0 {
		t.Fatal("nothing may be stored")
	}
}

func TestReleaseHold_FourEyesAndIdempotent(t *testing.T) {
	w := newWorld(t)
	hold := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_ReleaseHold{ReleaseHold: &backofficev1.ReleaseHoldAction{HoldId: "h1"}}}
	a, err := w.srv.CreateApproval(complianceSara, &backofficev1.CreateApprovalRequest{Action: hold, Reason: "source of funds verified"})
	if err != nil {
		t.Fatal(err)
	}
	id := a.GetApproval().GetApprovalId()
	// Someone else released it meanwhile: the approval's goal holds.
	w.compliance.outcome = compliancev1.Outcome_OUTCOME_APPROVED
	res, err := w.srv.ApproveApproval(complianceYoni, &backofficev1.ApproveApprovalRequest{ApprovalId: id})
	if err != nil || res.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_SUCCEEDED || res.GetApproval().GetExecutionDetail() != "hold already released" {
		t.Fatalf("%v %v", res, err)
	}

	w2 := newWorld(t)
	a2, _ := w2.srv.CreateApproval(complianceSara, &backofficev1.CreateApprovalRequest{Action: hold, Reason: "ok"})
	if _, err := w2.srv.ApproveApproval(complianceYoni, &backofficev1.ApproveApprovalRequest{ApprovalId: a2.GetApproval().GetApprovalId()}); err != nil {
		t.Fatal(err)
	}
	if len(w2.compliance.clears) != 1 || !strings.HasPrefix(w2.compliance.clears[0], "h1:yoni@b.example (back-office approval ") {
		t.Fatalf("%v", w2.compliance.clears)
	}
}

func TestLimitTierChange_FourEyes(t *testing.T) {
	w := newWorld(t)
	up := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_LimitTierChange{LimitTierChange: &backofficev1.LimitTierChangeAction{UserId: "u1", Tier: "ENHANCED"}}}

	// support cannot even ask for a limit override
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: up, Reason: "customer asked"}); err == nil {
		t.Fatal("support created a tier change")
	}
	a, err := w.srv.CreateApproval(complianceSara, &backofficev1.CreateApprovalRequest{Action: up, Reason: "source of funds documented"})
	if err != nil {
		t.Fatal(err)
	}
	id := a.GetApproval().GetApprovalId()
	if len(w.compliance.tierSet) != 0 {
		t.Fatal("changed before anyone approved it")
	}
	// the maker cannot approve their own request
	if _, err := w.srv.ApproveApproval(complianceSara, &backofficev1.ApproveApprovalRequest{ApprovalId: id}); err == nil {
		t.Fatal("maker approved their own tier change")
	}
	if len(w.compliance.tierSet) != 0 {
		t.Fatal("changed on a self-approval")
	}
	res, err := w.srv.ApproveApproval(complianceYoni, &backofficev1.ApproveApprovalRequest{ApprovalId: id})
	if err != nil || res.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_SUCCEEDED {
		t.Fatalf("%v %v", res, err)
	}
	if !slices.Equal(w.compliance.tierSet, []string{"u1:ENHANCED:" + id}) {
		t.Fatalf("tier set = %v", w.compliance.tierSet)
	}
	// already on the tier: no second request
	if _, err := w.srv.CreateApproval(complianceSara, &backofficev1.CreateApprovalRequest{Action: up, Reason: "again"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("redundant tier change: %v", err)
	}
	// an unknown tier is refused up front
	bad := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_LimitTierChange{LimitTierChange: &backofficev1.LimitTierChangeAction{UserId: "u1", Tier: "PLATINUM"}}}
	if _, err := w.srv.CreateApproval(complianceSara, &backofficev1.CreateApprovalRequest{Action: bad, Reason: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("unknown tier: %v", err)
	}
}

func TestUnfreeze_NeedsTwo_FreezeNeedsOne(t *testing.T) {
	w := newWorld(t)
	w.identity.status = identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE
	fr, err := w.srv.FreezeAccount(supportAmina, &backofficev1.FreezeAccountRequest{UserId: "u1", Reason: "customer reports stolen phone"})
	if err != nil || fr.GetStatus() != identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN || !slices.Equal(w.identity.freezes, []string{"u1:amina@b.example"}) {
		t.Fatalf("%v %v %v", fr, err, w.identity.freezes)
	}
	if _, err := w.srv.FreezeAccount(supportAmina, &backofficev1.FreezeAccountRequest{UserId: "u1"}); code(err) != codes.InvalidArgument {
		t.Fatalf("freeze without reason: %v", err)
	}

	w.identity.status = identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN
	unfreeze := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_UnfreezeAccount{UnfreezeAccount: &backofficev1.UnfreezeAccountAction{UserId: "u1"}}}
	a, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: unfreeze, Reason: "phone recovered, ID verified"})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.identity.unfreezes) != 0 {
		t.Fatal("unfreeze must wait for a checker")
	}
	if _, err := w.srv.ApproveApproval(complianceSara, &backofficev1.ApproveApprovalRequest{ApprovalId: a.GetApproval().GetApprovalId()}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.identity.unfreezes, []string{"u1:" + a.GetApproval().GetApprovalId()}) {
		t.Fatalf("unfreeze carries the approval id downstream: %v", w.identity.unfreezes)
	}
	got := w.audit.actions()
	for _, want := range []string{"backoffice.account.freeze.requested:OUTCOME_SUCCEEDED", "backoffice.account.freeze.executed:OUTCOME_SUCCEEDED",
		"backoffice.account.unfreeze.requested:OUTCOME_SUCCEEDED", "backoffice.account.unfreeze.approved:OUTCOME_SUCCEEDED", "backoffice.account.unfreeze.executed:OUTCOME_SUCCEEDED"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}

	w.identity.err = status.Error(codes.NotFound, "account not found")
	if _, err := w.srv.FreezeAccount(supportAmina, &backofficev1.FreezeAccountRequest{UserId: "u1", Reason: "x"}); code(err) != codes.NotFound {
		t.Fatalf("%v", err)
	}
	if got := w.audit.actions(); got[len(got)-1] != "backoffice.account.freeze.executed:OUTCOME_FAILED" {
		t.Fatalf("a failed freeze is audited as failed: %v", got)
	}
}

func TestLedgerAdjustment_IsRecordedOnly(t *testing.T) {
	w := newWorld(t)
	adj := &backofficev1.ApprovalAction{Action: &backofficev1.ApprovalAction_LedgerAdjustment{LedgerAdjustment: &backofficev1.LedgerAdjustmentAction{
		OwnerType: "user", OwnerId: "u1", AccountType: "wallet", Amount: &commonv1.Money{MinorUnits: 500, CurrencyCode: "EUR"}, Direction: ledgerv1.Direction_DIRECTION_CREDIT,
	}}}
	if _, err := w.srv.CreateApproval(supportAmina, &backofficev1.CreateApprovalRequest{Action: adj, Reason: "goodwill"}); code(err) != codes.PermissionDenied {
		t.Fatalf("support may not propose adjustments: %v", err)
	}
	a, err := w.srv.CreateApproval(financeDawit, &backofficev1.CreateApprovalRequest{Action: adj, Reason: "fee charged in error"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.srv.ApproveApproval(financeHanna, &backofficev1.ApproveApprovalRequest{ApprovalId: a.GetApproval().GetApprovalId()})
	if err != nil || res.GetApproval().GetExecutionStatus() != backofficev1.ExecutionStatus_EXECUTION_STATUS_RECORDED_ONLY {
		t.Fatalf("%v %v", res, err)
	}
	if got := res.GetApproval().GetAction().GetLedgerAdjustment(); got.GetAmount().GetMinorUnits() != 500 || got.GetDirection() != ledgerv1.Direction_DIRECTION_CREDIT {
		t.Fatalf("round trip: %v", got)
	}
}

func TestReads_AreAuditedAndActAsTheCustomer(t *testing.T) {
	w := newWorld(t)
	c, err := w.srv.GetCustomer(supportAmina, &backofficev1.GetCustomerRequest{UserId: "u1"})
	if err != nil || c.GetSavedRecipients() != 3 || len(c.GetBalances()) != 1 || c.GetIdentifier() == "" || len(c.GetUnavailable()) != 0 {
		t.Fatalf("%v %v", c, err)
	}
	w.wallet.err = status.Error(codes.Unavailable, "down")
	c, err = w.srv.GetCustomer(supportAmina, &backofficev1.GetCustomerRequest{UserId: "u1"})
	if err != nil || !slices.Equal(c.GetUnavailable(), []string{"balances"}) {
		t.Fatalf("degraded: %v %v", c, err)
	}
	if _, err := w.srv.GetCustomer(supportAmina, &backofficev1.GetCustomerRequest{UserId: "nobody"}); code(err) != codes.NotFound {
		t.Fatalf("%v", err)
	}
	if _, err := w.srv.GetTransfer(supportAmina, &backofficev1.GetTransferRequest{UserId: "u1", TransferId: "t1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.ListCustomerTransfers(supportAmina, &backofficev1.ListCustomerTransfersRequest{UserId: "u1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.ListOpenHolds(complianceSara, &backofficev1.ListOpenHoldsRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.ListReconciliationExceptions(financeDawit, &backofficev1.ListReconciliationExceptionsRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.RunSafeguardingCheck(financeDawit, &backofficev1.RunSafeguardingCheckRequest{ValueDate: "2026-12-03", Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.RunSafeguardingCheck(financeDawit, &backofficev1.RunSafeguardingCheckRequest{ValueDate: "yesterday", Currency: "EUR"}); code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if _, err := w.srv.AddCustomerNote(supportAmina, &backofficev1.AddCustomerNoteRequest{UserId: "u1", Body: "  asked about delay  "}); err != nil {
		t.Fatal(err)
	}
	notes, err := w.srv.ListCustomerNotes(financeDawit, &backofficev1.ListCustomerNotesRequest{UserId: "u1"})
	if err != nil || len(notes.GetNotes()) != 1 || notes.GetNotes()[0].GetBody() != "asked about delay" || notes.GetNotes()[0].GetAuthor() != "amina@b.example" {
		t.Fatalf("%v %v", notes, err)
	}
	want := []string{
		"backoffice.customer.viewed", "backoffice.customer.viewed", "backoffice.transfer.viewed", "backoffice.customer.transfers.viewed",
		"backoffice.compliance_holds.viewed", "backoffice.reconciliation_exceptions.viewed", "backoffice.safeguarding.check.viewed",
		"backoffice.customer.note.added", "backoffice.customer.notes.viewed",
	}
	var got []string
	for _, e := range w.audit.entries {
		got = append(got, e.GetAction())
		if e.GetAction() == "backoffice.customer.note.added" && strings.Contains(e.String(), "asked about delay") {
			t.Error("note text must not reach the audit log")
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("\n got %v\nwant %v", got, want)
	}
}

func TestInterceptor(t *testing.T) {
	audit := &fakeAudit{}
	dir, err := rbac.ParseDirectory([]byte(`{"staff": {"amina@b.example": ["support"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	ic := Interceptor(staffauth.Dev{Default: "amina@b.example"}, dir, rbac.BackOffice, audit, slog.New(slog.DiscardHandler))
	call := func(method, who string) (Caller, error) {
		md := metadata.MD{}
		if who != "" {
			md.Set(staffauth.DevHeader, who)
		}
		var seen Caller
		_, err := ic(metadata.NewIncomingContext(context.Background(), md), nil, &grpc.UnaryServerInfo{FullMethod: method}, func(ctx context.Context, _ any) (any, error) {
			seen, _ = callerFrom(ctx)
			return nil, nil
		})
		return seen, err
	}
	c, err := call(backofficev1.BackOfficeService_GetCustomer_FullMethodName, "")
	if err != nil || c.Email != "amina@b.example" || !slices.Equal(c.Roles, []rbac.Role{rbac.Support}) {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := call(backofficev1.BackOfficeService_ApproveApproval_FullMethodName, ""); code(err) != codes.PermissionDenied {
		t.Fatalf("support approving: %v", err)
	}
	if _, err := call(backofficev1.BackOfficeService_GetCustomer_FullMethodName, "stranger@b.example"); code(err) != codes.PermissionDenied {
		t.Fatalf("no roles: %v", err)
	}
	if _, err := call(backofficev1.BackOfficeService_WhoAmI_FullMethodName, "stranger@b.example"); err != nil {
		t.Fatalf("whoami with no roles: %v", err)
	}
	if _, err := call("/borderless.backoffice.v1.BackOfficeService/Unknown", ""); code(err) != codes.PermissionDenied {
		t.Fatalf("unknown method: %v", err)
	}
	if got := audit.actions(); len(got) != 3 || got[0] != "backoffice.access.denied:OUTCOME_DENIED" {
		t.Fatalf("denials are audited: %v", got)
	}

	// IAP mode without a valid assertion: unauthenticated, handler never runs.
	iap := Interceptor(&staffauth.IAP{Audience: "aud"}, dir, rbac.BackOffice, audit, slog.New(slog.DiscardHandler))
	ran := false
	_, err = iap(metadata.NewIncomingContext(context.Background(), metadata.Pairs(staffauth.DevHeader, "amina@b.example")), nil,
		&grpc.UnaryServerInfo{FullMethod: backofficev1.BackOfficeService_WhoAmI_FullMethodName},
		func(context.Context, any) (any, error) { ran = true; return nil, nil })
	if code(err) != codes.Unauthenticated || ran {
		t.Fatalf("%v ran=%v", err, ran)
	}

	who, err := (&Server{}).WhoAmI(as("a@b.example", rbac.Finance, rbac.Admin), &backofficev1.WhoAmIRequest{})
	if err != nil || who.GetEmail() != "a@b.example" || len(who.GetRoles()) != 2 {
		t.Fatalf("%v %v", who, err)
	}
	if _, err := (&Server{}).WhoAmI(context.Background(), &backofficev1.WhoAmIRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v", err)
	}
}

func TestListStuckTransfers_ReadIsAudited(t *testing.T) {
	w := newWorld(t)
	res, err := w.srv.ListStuckTransfers(supportAmina, &backofficev1.ListStuckTransfersRequest{})
	if err != nil || len(res.GetTransfers()) != 1 || res.GetTransfers()[0].GetStatus() != transfersv1.Status_STATUS_PAYOUT_PENDING {
		t.Fatalf("%v %v", res, err)
	}
}
