package saga

import (
	"errors"
	"fmt"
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

// payoutOptions keep retrying a payout through transient errors (partner
// API timeouts, network blips) for up to two hours. The call is idempotent
// on its key, so a retry can never pay twice; giving up early instead
// would refund the sender while the partner may already have paid. A
// business refusal is non-retryable and still fails at once.
var payoutOptions = workflow.ActivityOptions{
	StartToCloseTimeout:    30 * time.Second,
	ScheduleToCloseTimeout: 2 * time.Hour,
	RetryPolicy:            &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute},
}

// compensationOptions keep the reversal and the release retrying for a day:
// stopping after a few seconds would leave the sender's money stuck in
// flight (the ledger's stale-hold check would then page someone).
var compensationOptions = workflow.ActivityOptions{
	StartToCloseTimeout:    30 * time.Second,
	ScheduleToCloseTimeout: 24 * time.Hour,
	RetryPolicy:            &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute},
}

// errCancelRequested unwinds a wait when the sender cancels during it.
var errCancelRequested = errors.New("the sender cancelled the transfer")

// TransferWorkflow is the transfer saga: one workflow execution per
// transfer. Any failure after money was collected runs the compensation
// path; a failure before that just fails the transfer, since nothing
// needs undoing.
//
// The sender can cancel (UpdateCancel) until the moment the recipient's
// payout is started. The update handler and this function run on the same
// workflow thread, so "payout started" and "cancel accepted" can never both
// be true: a cancel is checked between steps, and the instant the saga
// commits to paying out it refuses any later one.
func TransferWorkflow(ctx workflow.Context, input Input) (State, error) {
	var a *Activities
	logger := workflow.GetLogger(ctx)

	state := State{
		StartedAt:           workflow.Now(ctx),
		RecipientID:         input.RecipientID,
		SavedRecipientID:    input.SavedRecipientID,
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
	var cancelRequested, payoutStarted bool

	if err := workflow.SetUpdateHandler(ctx, UpdateCancel, func(ctx workflow.Context, reason string) (CancelResult, error) {
		if payoutStarted {
			return CancelResult{Reason: ReasonPayoutStarted}, nil
		}
		if !cancelRequested {
			workflow.GetLogger(ctx).Info("cancel requested", "reason", reason)
			cancelRequested = true
			state.PlainLanguageStatus = "Cancelling your transfer"
			state.PlainLanguageDetail = ""
		}
		return CancelResult{Accepted: true}, nil
	}); err != nil {
		return state, err
	}

	// cancelNow stops the transfer and gives back whatever was taken. Nothing
	// held means nothing to return; otherwise the settlement is reversed and
	// the hold released, exactly as for a failure, but it ends as a cancel,
	// not a failure, and is not an error.
	cancelNow := func() (State, error) {
		if !fundsHeld {
			state.Status = StatusCancelled
			state.PlainLanguageStatus = "Transfer cancelled"
			state.PlainLanguageDetail = "No money was taken."
			state.HumanEscalationAvailable = false
			return state, nil
		}
		var compErr error
		state, compErr = runCompensation(ctx, input, quote, state, ledgerPayInPosted, nil)
		if compErr == nil {
			state.Status = StatusRefunded
			state.PlainLanguageStatus = "Transfer cancelled"
			state.PlainLanguageDetail = "Your money is back in your balance."
			state.HumanEscalationAvailable = false
		}
		return state, compErr
	}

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
	if cancelRequested {
		return cancelNow()
	}

	// 2. Compliance; a hold pauses the saga until an operator clears it.
	var check ComplianceCheck
	if err := workflow.ExecuteActivity(ctx, a.RunComplianceCheck, input, quote).Get(ctx, &check); err != nil {
		return fail(err, "Your transfer could not be started", "We couldn't complete our safety review. No money was collected.")
	}
	advance(StatusComplianceReview, "Running a quick review")
	if cancelRequested {
		return cancelNow()
	}
	if check.Refused {
		// Not a review: the sender has to fix something (for example finish
		// verifying their identity). Nothing was taken.
		return fail(fmt.Errorf("compliance refused the transfer: %s", check.RefusalCode), "We can't send this yet", check.Reason)
	}
	if check.Held {
		state.PlainLanguageStatus = "Your transfer is being reviewed"
		state.PlainLanguageDetail = check.Reason
		state.HumanEscalationAvailable = true
		if err := waitForHoldClear(ctx, a, check.HoldID, func() bool { return cancelRequested }); err != nil {
			if errors.Is(err, errCancelRequested) {
				return cancelNow()
			}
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
	if cancelRequested {
		return cancelNow()
	}

	// 4. Settle the hold in the ledger.
	if err := workflow.ExecuteActivity(ctx, a.PostLedgerEntryPayIn, input, quote).Get(ctx, nil); err != nil {
		return fail(err, "", "")
	}
	ledgerPayInPosted = true
	advance(StatusPayInSettled, "Payment received")
	if cancelRequested {
		return cancelNow()
	}

	// 5. Pay the recipient. From here a cancel is refused: the recipient is
	// about to be paid, and that cannot be taken back.
	payoutStarted = true
	advance(StatusPayoutPending, "Sending to your recipient")
	var payout PartnerResult
	if err := workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, payoutOptions), a.InitiatePayout, input, quote).Get(ctx, &payout); err != nil {
		if isType(err, errTypeMissingInfo) {
			// The recipient was not paid, so the sender gets their money back.
			return fail(err, "We couldn't send this transfer", "The payout partner needs more details about you or your recipient. Your money is back in your balance.")
		}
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

// waitForHoldClear polls compliance until the hold clears, HoldMaxWait
// elapses, or the sender cancels.
func waitForHoldClear(ctx workflow.Context, a *Activities, holdID string, cancelled func() bool) error {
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
		// Sleep until the next poll, but wake the moment the sender cancels.
		if _, err := workflow.AwaitWithTimeout(ctx, HoldPollInterval, cancelled); err != nil {
			return err
		}
		if cancelled() {
			return errCancelRequested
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
	// Giving money back must not give up on a short outage: these steps are
	// idempotent, so they retry for as long as compensationOptions allows.
	ctx = workflow.WithActivityOptions(ctx, compensationOptions)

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
