package saga

import (
	"errors"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// HoldPollInterval is how often the saga checks whether a compliance
// hold has been cleared.
const HoldPollInterval = 30 * time.Second

// HoldMaxWait bounds how long a transfer waits on a hold before
// failing. Compliance's own review estimate is 2h; this is the outer
// limit, well inside Temporal's per-workflow history budget at the
// poll interval above.
const HoldMaxWait = 12 * time.Hour

// TransferWorkflow is the transfer saga: one workflow execution per
// transfer. Any failure after money was collected runs the compensation
// path; a failure before that just fails the transfer, since nothing
// needs undoing.
func TransferWorkflow(ctx workflow.Context, input Input) (State, error) {
	var a *Activities
	logger := workflow.GetLogger(ctx)

	state := State{
		Status:              StatusQuoteReserved,
		PlainLanguageStatus: "Getting your transfer started",
	}
	if err := workflow.SetQueryHandler(ctx, QueryGetState, func() (State, error) { return state, nil }); err != nil {
		return state, err
	}

	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
	})

	advance := func(s Status, plain string) {
		state.Status = s
		state.PlainLanguageStatus = plain
		state.PlainLanguageDetail = ""
	}

	// Which side effects have happened decides what compensation owes.
	var payInCollected, ledgerPayInPosted bool
	var quote Quote

	fail := func(err error, plain, detail string) (State, error) {
		logger.Error("transfer failed", "error", err)
		if !payInCollected {
			state.Status = StatusFailed
			state.PlainLanguageStatus = plain
			state.PlainLanguageDetail = detail
			return state, err
		}
		// Assign back to state: the query handler closes over it, so a
		// GetTransfer after failure must see the compensation outcome.
		var compErr error
		state, compErr = runCompensation(ctx, input, quote, state, payInCollected, ledgerPayInPosted, err)
		return state, compErr
	}

	// 1. Reserve the locked quote.
	if err := workflow.ExecuteActivity(ctx, a.ReserveQuote, input).Get(ctx, &quote); err != nil {
		return fail(err, "Your transfer could not be started", "Your rate is no longer available. No money was collected — please start again.")
	}
	advance(StatusQuoteReserved, "Confirming your rate")

	// 2. Compliance; a hold pauses the saga until an operator clears it.
	var check ComplianceCheck
	if err := workflow.ExecuteActivity(ctx, a.RunComplianceCheck, input, quote).Get(ctx, &check); err != nil {
		return fail(err, "Your transfer could not be started", "We couldn't complete our safety review. No money was collected.")
	}
	advance(StatusComplianceReview, "Running a quick review")
	if check.Held {
		state.PlainLanguageStatus = "Your transfer is being reviewed"
		state.PlainLanguageDetail = check.Reason
		state.HumanEscalationAvailable = true
		if err := waitForHoldClear(ctx, a, check.HoldID); err != nil {
			return fail(err, "Your transfer could not be completed", "The review did not finish in time. No money was collected.")
		}
		advance(StatusComplianceReview, "Review complete")
	}

	// 3. Collect the sender's money.
	advance(StatusPayInPending, "Collecting your payment")
	var payIn PartnerResult
	if err := workflow.ExecuteActivity(ctx, a.InitiatePayIn, input, quote).Get(ctx, &payIn); err != nil {
		return fail(err, "Your payment didn't go through", "We couldn't collect your payment. No money was taken.")
	}
	payInCollected = true

	// 4. Record it.
	if err := workflow.ExecuteActivity(ctx, a.PostLedgerEntryPayIn, input, quote).Get(ctx, nil); err != nil {
		return fail(err, "", "")
	}
	ledgerPayInPosted = true
	advance(StatusPayInSettled, "Payment received")

	// 5. Pay the recipient.
	advance(StatusPayoutPending, "Sending to your recipient")
	var payout PartnerResult
	if err := workflow.ExecuteActivity(ctx, a.InitiatePayout, input, quote).Get(ctx, &payout); err != nil {
		return fail(err, "", "")
	}

	// 6. Record the conversion and payout.
	if err := workflow.ExecuteActivity(ctx, a.PostLedgerEntryPayout, input, quote).Get(ctx, nil); err != nil {
		return fail(err, "", "")
	}
	state.PlainLanguageStatus = "Payout recorded"

	// 7. Announce completion.
	if err := workflow.ExecuteActivity(ctx, a.EmitTransferCompletedEvent, input).Get(ctx, nil); err != nil {
		return fail(err, "", "")
	}
	advance(StatusCompleted, "Delivered")
	return state, nil
}

// waitForHoldClear polls compliance until the hold clears or
// HoldMaxWait elapses.
func waitForHoldClear(ctx workflow.Context, a *Activities, holdID string) error {
	deadline := workflow.Now(ctx).Add(HoldMaxWait)
	for {
		var cleared bool
		if err := workflow.ExecuteActivity(ctx, a.CheckHoldCleared, holdID).Get(ctx, &cleared); err != nil {
			return err
		}
		if cleared {
			return nil
		}
		if workflow.Now(ctx).After(deadline) {
			return errors.New("compliance hold not cleared within the maximum wait")
		}
		if err := workflow.Sleep(ctx, HoldPollInterval); err != nil {
			return err
		}
	}
}

// runCompensation undoes what already happened: refund the collected
// money at the partner, post reversing ledger entries for what the
// ledger recorded, and emit a failure event — never a silent drop.
func runCompensation(ctx workflow.Context, input Input, quote Quote, state State, payInCollected, ledgerPayInPosted bool, causeErr error) (State, error) {
	logger := workflow.GetLogger(ctx)
	logger.Info("running compensation", "transfer_id", input.TransferID)

	var a *Activities
	var compensationErr error

	if payInCollected {
		if err := workflow.ExecuteActivity(ctx, a.RefundPayIn, input).Get(ctx, nil); err != nil {
			compensationErr = errors.Join(compensationErr, err)
		}
	}
	if ledgerPayInPosted {
		if err := workflow.ExecuteActivity(ctx, a.PostReversalLedgerEntry, input, quote).Get(ctx, nil); err != nil {
			compensationErr = errors.Join(compensationErr, err)
		}
	}
	if err := workflow.ExecuteActivity(ctx, a.EmitTransferFailedEvent, input).Get(ctx, nil); err != nil {
		compensationErr = errors.Join(compensationErr, err)
	}

	state.Status = StatusFailed
	state.PlainLanguageStatus = "Your transfer didn't go through"
	state.PlainLanguageDetail = "Your payment has been refunded."
	state.HumanEscalationAvailable = true

	if compensationErr != nil {
		logger.Error("compensation itself failed — requires manual intervention", "error", compensationErr)
		state.PlainLanguageDetail = "Something went wrong refunding your payment. Our team has been alerted and will contact you."
		return state, errors.Join(causeErr, compensationErr)
	}
	return state, causeErr
}
