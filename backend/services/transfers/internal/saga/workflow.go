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
		StartedAt:           workflow.Now(ctx),
		RecipientID:         input.RecipientID,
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
	// fundsHeld: the money left the wallet. ledgerPayInPosted: the hold was
	// settled in the ledger. Once the recipient has been paid there is no way
	// back, so from then on the saga only moves forward (see step 6).
	var fundsHeld, ledgerPayInPosted bool
	var quote Quote

	fail := func(err error, plain, detail string) (State, error) {
		logger.Error("transfer failed", "error", err)
		if !fundsHeld {
			state.Status = StatusFailed
			state.PlainLanguageStatus = plain
			state.PlainLanguageDetail = detail
			return state, err
		}
		// Assign back to state: the query handler closes over it, so a
		// GetTransfer after failure must see the compensation outcome.
		var compErr error
		state, compErr = runCompensation(ctx, input, quote, state, ledgerPayInPosted, err)
		return state, compErr
	}

	// 1. Reserve the locked quote.
	if err := workflow.ExecuteActivity(ctx, a.ReserveQuote, input).Get(ctx, &quote); err != nil {
		return fail(err, "Your transfer could not be started", "Your rate is no longer available. No money was collected — please start again.")
	}
	state.Send, state.Receive = quote.Send, quote.Receive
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

	// 3. Take the sender's money out of their wallet and hold it.
	advance(StatusPayInPending, "Taking it from your balance")
	if err := workflow.ExecuteActivity(ctx, a.HoldFunds, input, quote).Get(ctx, nil); err != nil {
		if isType(err, errTypeFunds) {
			return fail(err, "Not enough in your balance", "Your balance doesn't cover this transfer. No money was taken.")
		}
		return fail(err, "Your payment didn't go through", "We couldn't take the money from your balance. No money was taken.")
	}
	fundsHeld = true

	// 4. Settle the hold in the ledger.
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

	// 6. Record the conversion and payout. The recipient has been paid, so a
	// failure here must never refund the sender: it is retried until it
	// posts (idempotent), and only a long outage is surfaced for a person.
	bookCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    30 * time.Second,
		ScheduleToCloseTimeout: 24 * time.Hour,
		RetryPolicy:            &temporal.RetryPolicy{InitialInterval: time.Second, MaximumInterval: time.Minute},
	})
	if err := workflow.ExecuteActivity(bookCtx, a.PostLedgerEntryPayout, input, quote).Get(ctx, nil); err != nil {
		logger.Error("recipient was paid but the payout could not be booked — needs manual intervention", "error", err)
		state.Status = StatusFailed
		state.PlainLanguageStatus = "Your transfer was sent"
		state.PlainLanguageDetail = "Your recipient has been paid. We're finishing our records and will be in touch."
		state.HumanEscalationAvailable = true
		return state, err
	}
	state.PlainLanguageStatus = "Payout recorded"

	// 7. Announce completion. Best effort: the money has moved, so a failed
	// announcement must not undo or fail the transfer.
	if err := workflow.ExecuteActivity(ctx, a.EmitTransferCompletedEvent, input).Get(ctx, nil); err != nil {
		logger.Warn("could not announce the completed transfer", "error", err)
	}
	advance(StatusCompleted, "Delivered")
	return state, nil
}

// isType reports whether err is a Temporal application error of the given type.
func isType(err error, typ string) bool {
	var appErr *temporal.ApplicationError
	return errors.As(err, &appErr) && appErr.Type() == typ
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

// runCompensation undoes what already happened, in the order the ledger
// allows: first reverse the settlement (putting the money back in the
// sender's in-flight account), then release it to their wallet, and emit a
// failure event. Nothing is dropped silently.
func runCompensation(ctx workflow.Context, input Input, quote Quote, state State, ledgerPayInPosted bool, causeErr error) (State, error) {
	logger := workflow.GetLogger(ctx)
	logger.Info("running compensation", "transfer_id", input.TransferID)

	var a *Activities
	var compensationErr error

	if ledgerPayInPosted {
		if err := workflow.ExecuteActivity(ctx, a.PostReversalLedgerEntry, input, quote).Get(ctx, nil); err != nil {
			compensationErr = errors.Join(compensationErr, err)
		}
	}
	if compensationErr == nil {
		if err := workflow.ExecuteActivity(ctx, a.ReleaseFunds, input, quote).Get(ctx, nil); err != nil {
			compensationErr = errors.Join(compensationErr, err)
		}
	}
	if err := workflow.ExecuteActivity(ctx, a.EmitTransferFailedEvent, input).Get(ctx, nil); err != nil {
		logger.Warn("could not announce the failed transfer", "error", err)
	}

	state.Status = StatusFailed
	state.PlainLanguageStatus = "Your transfer didn't go through"
	state.PlainLanguageDetail = "Your money is back in your balance."
	state.HumanEscalationAvailable = true

	if compensationErr != nil {
		logger.Error("compensation itself failed — requires manual intervention", "error", compensationErr)
		state.PlainLanguageDetail = "Something went wrong returning your money. Our team has been alerted and will contact you."
		return state, errors.Join(causeErr, compensationErr)
	}
	return state, causeErr
}
