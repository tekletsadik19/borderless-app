package saga

import (
	"context"
	"fmt"
	"strings"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
)

// PayInPartnerID is the pay-in rail every transfer uses today.
const PayInPartnerID = "sepa_demo_bank"

// Activities groups every step of the transfer saga as a method. The
// four client fields are the saga's only way to reach other services.
type Activities struct {
	Quotes     QuotesClient
	Compliance ComplianceClient
	Partners   PartnersClient
	Ledger     LedgerClient
}

// Non-retryable error types the workflow can branch on. A business
// outcome (declined, quote expired) will not change on retry, so
// Temporal must not burn its retry budget on it.
const (
	errTypeQuote   = "QuoteUnavailable"
	errTypePayIn   = "PayInFailed"
	errTypePayout  = "PayoutFailed"
	errTypeInvalid = "InvalidInput"
)

// ReserveQuote loads the locked quote the sender confirmed. Every later
// step charges and pays out exactly these figures.
func (a *Activities) ReserveQuote(ctx context.Context, input Input) (Quote, error) {
	q, err := a.Quotes.GetLockedQuote(ctx, input.QuoteID)
	if err != nil {
		return Quote{}, temporal.NewNonRetryableApplicationError("locked quote unavailable: "+err.Error(), errTypeQuote, err)
	}
	return q, nil
}

// RunComplianceCheck asks compliance whether this transfer may proceed.
func (a *Activities) RunComplianceCheck(ctx context.Context, input Input, q Quote) (ComplianceCheck, error) {
	return a.Compliance.CheckTransfer(ctx, input.TransferID, input.UserID, q.Send)
}

// CheckHoldCleared reports whether an operator has cleared the hold.
func (a *Activities) CheckHoldCleared(ctx context.Context, holdID string) (bool, error) {
	return a.Compliance.HoldCleared(ctx, holdID)
}

// InitiatePayIn collects the sender's money. A decline is a
// non-retryable failure: nothing was collected, so there is nothing to
// compensate.
func (a *Activities) InitiatePayIn(ctx context.Context, input Input, q Quote) (PartnerResult, error) {
	res, err := a.Partners.InitiatePayIn(ctx, key(input.TransferID, "partner", "payin"), input.TransferID, PayInPartnerID, q.Send)
	if err != nil {
		return PartnerResult{}, err
	}
	if !res.Succeeded {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError("pay-in failed: "+res.FailureReason, errTypePayIn, nil)
	}
	return res, nil
}

// PostLedgerEntryPayIn records the collected money in the ledger.
func (a *Activities) PostLedgerEntryPayIn(ctx context.Context, input Input, q Quote) error {
	accts, err := a.resolveAccounts(ctx, input, q)
	if err != nil {
		return err
	}
	return a.Ledger.PostEntries(ctx, txID(input.TransferID, "payin"), payInEntries(accts, input.TransferID, q))
}

// InitiatePayout delivers the recipient's money.
func (a *Activities) InitiatePayout(ctx context.Context, input Input, q Quote) (PartnerResult, error) {
	partnerID, recipientRef, err := parseRecipient(input.RecipientID)
	if err != nil {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError(err.Error(), errTypeInvalid, err)
	}
	res, err := a.Partners.InitiatePayout(ctx, key(input.TransferID, "partner", "payout"), input.TransferID, partnerID, recipientRef, q.Receive)
	if err != nil {
		return PartnerResult{}, err
	}
	if !res.Succeeded {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError("payout failed: "+res.FailureReason, errTypePayout, nil)
	}
	return res, nil
}

// PostLedgerEntryPayout records the FX conversion and payout.
func (a *Activities) PostLedgerEntryPayout(ctx context.Context, input Input, q Quote) error {
	accts, err := a.resolveAccounts(ctx, input, q)
	if err != nil {
		return err
	}
	return a.Ledger.PostEntries(ctx, txID(input.TransferID, "payout"), payoutEntries(accts, input.TransferID, q))
}

// EmitTransferCompletedEvent is still a logging stub: publishing goes
// through the transactional outbox to Kafka, which no consumer reads
// yet (the chat and notifications services don't exist), so a real
// implementation would have nothing to deliver to.
func (a *Activities) EmitTransferCompletedEvent(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: emit TransferCompleted event", "transfer_id", input.TransferID)
	return nil
}

// RefundPayIn is a logging stub: partner-adapters has no refund RPC
// yet, so returning the sender's money at the partner can't be
// requested. The ledger side of the refund (PostReversalLedgerEntry)
// is real.
func (a *Activities) RefundPayIn(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: refund pay-in at partner (no refund RPC yet)", "transfer_id", input.TransferID)
	return nil
}

// PostReversalLedgerEntry posts the exact inverse of the pay-in entries.
func (a *Activities) PostReversalLedgerEntry(ctx context.Context, input Input, q Quote) error {
	accts, err := a.resolveAccounts(ctx, input, q)
	if err != nil {
		return err
	}
	return a.Ledger.PostEntries(ctx, txID(input.TransferID, "reversal"), reversalEntries(accts, input.TransferID, q))
}

// EmitTransferFailedEvent is a logging stub for the same reason as
// EmitTransferCompletedEvent.
func (a *Activities) EmitTransferFailedEvent(ctx context.Context, input Input) error {
	activity.GetLogger(ctx).Info("stub: emit TransferFailed event", "transfer_id", input.TransferID)
	return nil
}

// resolveAccounts ensures every ledger account this transfer posts
// against exists. Idempotent, so it is safe to run at the top of every
// posting activity and on every retry.
func (a *Activities) resolveAccounts(ctx context.Context, input Input, q Quote) (ledgerAccounts, error) {
	partnerID, _, err := parseRecipient(input.RecipientID)
	if err != nil {
		return ledgerAccounts{}, temporal.NewNonRetryableApplicationError(err.Error(), errTypeInvalid, err)
	}

	type spec struct {
		dst                                    *string
		ownerType, ownerName, currency, acctTy string
	}
	var out ledgerAccounts
	specs := []spec{
		{&out.SenderWalletEUR, "user", "user:" + input.UserID, q.Send.Currency, "wallet"},
		{&out.SettlementEUR, "internal", "internal:settlement", q.Send.Currency, "settlement"},
		{&out.FeeRevenueEUR, "internal", "internal:fee-revenue", q.Send.Currency, "revenue"},
		{&out.FXSuspenseEUR, "internal", "internal:fx", q.Send.Currency, "suspense"},
		{&out.FXSuspenseETB, "internal", "internal:fx", q.Receive.Currency, "suspense"},
		{&out.PayoutETB, "partner", "partner:" + partnerID, q.Receive.Currency, "settlement"},
	}
	for _, s := range specs {
		id, err := a.Ledger.EnsureAccount(ctx, s.ownerType, deterministicUUID(s.ownerName), s.currency, s.acctTy)
		if err != nil {
			return ledgerAccounts{}, fmt.Errorf("ensure %s/%s account: %w", s.ownerName, s.acctTy, err)
		}
		*s.dst = id
	}
	return out, nil
}

// parseRecipient splits "<partner>:<account_ref>".
func parseRecipient(recipientID string) (partnerID, ref string, err error) {
	partnerID, ref, ok := strings.Cut(recipientID, ":")
	if !ok || partnerID == "" || ref == "" {
		return "", "", fmt.Errorf("recipient_id %q must be \"<partner>:<account_ref>\"", recipientID)
	}
	return partnerID, ref, nil
}
