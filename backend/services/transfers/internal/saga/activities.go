package saga

import (
	"context"

	"go.temporal.io/sdk/activity"
)

// Activities groups every step of the transfer saga as a method, so a
// real implementation can later take dependencies (a quotes-fx client,
// a partner-adapters client, a ledger client) as struct fields without
// changing the workflow's ExecuteActivity call sites — only this
// struct's construction in main.go changes.
//
// Every method here is a Phase 1 stub: it logs via Temporal's
// activity-scoped logger and returns success immediately. None of them
// call another service yet.
type Activities struct{}

// ReserveQuote locks the transfer's exchange rate. Stub.
func (a *Activities) ReserveQuote(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: reserve quote", "transfer_id", input.TransferID, "quote_id", input.QuoteID)
	return nil
}

// RunComplianceCheck runs AML/KYC checks, possibly holding the
// transfer for review. Stub.
func (a *Activities) RunComplianceCheck(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: run compliance check", "transfer_id", input.TransferID)
	return nil
}

// InitiatePayIn collects funds from the sender. Stub.
func (a *Activities) InitiatePayIn(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: initiate pay-in", "transfer_id", input.TransferID)
	return nil
}

// PostLedgerEntryPayIn records the pay-in as settled in the ledger. Stub.
func (a *Activities) PostLedgerEntryPayIn(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: post ledger entry (pay-in settled)", "transfer_id", input.TransferID)
	return nil
}

// InitiatePayout delivers funds to the recipient. Stub.
func (a *Activities) InitiatePayout(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: initiate payout", "transfer_id", input.TransferID, "recipient_id", input.RecipientID)
	return nil
}

// PostLedgerEntryPayout records the payout as settled in the ledger. Stub.
func (a *Activities) PostLedgerEntryPayout(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: post ledger entry (payout settled)", "transfer_id", input.TransferID)
	return nil
}

// EmitTransferCompletedEvent publishes the transfer's completion event. Stub.
func (a *Activities) EmitTransferCompletedEvent(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: emit TransferCompleted event", "transfer_id", input.TransferID)
	return nil
}

// RefundPayIn, PostReversalLedgerEntry, and EmitTransferFailedEvent
// form the compensation path: run when any step after InitiatePayIn
// fails, per docs/architecture/ARCHITECTURE.md "Transfer saga
// (Temporal)" — "any failure after step 3 triggers RefundPayIn
// activity + PostLedgerEntry(reversal) + EmitTransferFailedEvent,
// never a silent drop."

// RefundPayIn reverses the sender's collected funds. Stub.
func (a *Activities) RefundPayIn(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: refund pay-in (compensation)", "transfer_id", input.TransferID)
	return nil
}

// PostReversalLedgerEntry records the refund as an offsetting ledger
// entry. Stub.
func (a *Activities) PostReversalLedgerEntry(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: post reversal ledger entry (compensation)", "transfer_id", input.TransferID)
	return nil
}

// EmitTransferFailedEvent publishes the transfer's failure event. Stub.
func (a *Activities) EmitTransferFailedEvent(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: emit TransferFailed event (compensation)", "transfer_id", input.TransferID)
	return nil
}
