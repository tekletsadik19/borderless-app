package saga

import (
	"errors"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// step names one leg of the saga for logging/error messages and
// carries the state a successful ExecuteActivity call for it should
// leave behind — kept as data (this slice) rather than seven near-
// identical if-blocks so the shape in
// docs/architecture/ARCHITECTURE.md "Transfer saga (Temporal)" reads
// the same way here as it does there.
type step struct {
	name                string
	activity            any
	resultStatus        Status
	plainLanguageStatus string
}

// TransferWorkflow is the transfer saga: one workflow execution per
// transfer. See internal/saga's package doc for what is and isn't
// implemented at this stage.
func TransferWorkflow(ctx workflow.Context, input Input) (State, error) {
	var a *Activities

	state := State{
		Status:              StatusQuoteReserved,
		PlainLanguageStatus: "Getting your transfer started",
	}

	if err := workflow.SetQueryHandler(ctx, QueryGetState, func() (State, error) {
		return state, nil
	}); err != nil {
		return state, err
	}

	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: 3,
		},
	})

	steps := []step{
		{"ReserveQuote", a.ReserveQuote, StatusQuoteReserved, "Confirming your rate"},
		{"RunComplianceCheck", a.RunComplianceCheck, StatusComplianceReview, "Running a quick review"},
		{"InitiatePayIn", a.InitiatePayIn, StatusPayInPending, "Collecting your payment"},
		{"PostLedgerEntryPayIn", a.PostLedgerEntryPayIn, StatusPayInSettled, "Payment received"},
		{"InitiatePayout", a.InitiatePayout, StatusPayoutPending, "Sending to your recipient"},
		{"PostLedgerEntryPayout", a.PostLedgerEntryPayout, StatusPayoutPending, "Payout recorded"},
		{"EmitTransferCompletedEvent", a.EmitTransferCompletedEvent, StatusCompleted, "Delivered"},
	}

	logger := workflow.GetLogger(ctx)

	// payInSettled tracks whether the saga has collected the sender's
	// money yet — everything from here on uses the compensation path
	// on failure instead of just surfacing the error, per
	// ARCHITECTURE.md: "any failure after step 3 triggers RefundPayIn".
	payInSettled := false

	for i, s := range steps {
		logger.Info("executing saga step", "step", s.name)

		if err := workflow.ExecuteActivity(ctx, s.activity, input).Get(ctx, nil); err != nil {
			logger.Error("saga step failed", "step", s.name, "error", err)

			if !payInSettled {
				state.Status = StatusFailed
				state.PlainLanguageStatus = "Your transfer could not be started"
				state.PlainLanguageDetail = "No money was collected."
				return state, err
			}

			return runCompensation(ctx, input, state, err)
		}

		if s.name == "PostLedgerEntryPayIn" {
			payInSettled = true
		}

		state.Status = s.resultStatus
		state.PlainLanguageStatus = s.plainLanguageStatus

		// A held compliance review is the one step the briefing calls
		// out by name as needing a "named path to a human" — surfaced
		// here so GetTransfer/StreamTransferStatus can show it as soon
		// as this step runs, even though RunComplianceCheck's stub
		// never actually holds a real transfer yet.
		if i == 1 {
			state.HumanEscalationAvailable = true
		}
	}

	return state, nil
}

// runCompensation implements the saga's compensation path: refund the
// pay-in, post a reversal ledger entry, and emit a failure event —
// never a silent drop, per ARCHITECTURE.md.
func runCompensation(ctx workflow.Context, input Input, state State, causeErr error) (State, error) {
	logger := workflow.GetLogger(ctx)
	logger.Info("running compensation", "transfer_id", input.TransferID)

	var a *Activities
	var compensationErr error

	if err := workflow.ExecuteActivity(ctx, a.RefundPayIn, input).Get(ctx, nil); err != nil {
		compensationErr = errors.Join(compensationErr, err)
	}
	if err := workflow.ExecuteActivity(ctx, a.PostReversalLedgerEntry, input).Get(ctx, nil); err != nil {
		compensationErr = errors.Join(compensationErr, err)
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
		return state, errors.Join(causeErr, compensationErr)
	}

	return state, causeErr
}
