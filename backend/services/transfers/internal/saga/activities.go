package saga

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
)

// Activities groups every step of the transfer saga as a method. The
// client fields are the saga's only way to reach other services.
type Activities struct {
	Quotes     QuotesClient
	Compliance ComplianceClient
	Wallet     WalletClient
	Partners   PartnersClient
	Ledger     LedgerClient
	// Notifier is optional (nil = no push). Notification is best-effort.
	Notifier NotifierClient
}

// notify pushes the outcome to the sender. It is outside the money path, so
// it has a short deadline and every error is swallowed: a down notifications
// service must not fail, retry or delay a finished transfer. The event id is
// derived from the transfer, so a retried activity sends nothing twice.
func (a *Activities) notify(ctx context.Context, input Input, kind string) {
	if a.Notifier == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	params := map[string]string{"recipient": input.RecipientName}
	if err := a.Notifier.Notify(ctx, input.TransferID+":"+kind, input.UserID, kind, params); err != nil {
		activity.GetLogger(ctx).Warn("notification not sent", "transfer_id", input.TransferID, "kind", kind, "error", err)
	}
}

// Non-retryable error types the workflow can branch on. A business
// outcome (declined, quote expired) will not change on retry, so
// Temporal must not burn its retry budget on it.
const (
	errTypeQuote   = "QuoteUnavailable"
	errTypeFunds   = "InsufficientFunds"
	errTypePayIn   = "PayInFailed"
	errTypePayout  = "PayoutFailed"
	errTypeInvalid = "InvalidInput"
	errTypeLedger  = "LedgerRefused"
	// errTypeMissingInfo: the payout needs payer or payee information that
	// is not there or that the partner refused.
	errTypeMissingInfo = "MissingInformation"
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
	return a.Compliance.CheckTransfer(ctx, input.TransferID, input.UserID, input.DeviceID, input.SessionID, q.Send, input.SavedRecipientID, input.RecipientName, input.RecipientID)
}

// CheckHoldCleared reports whether an operator has cleared the hold.
func (a *Activities) CheckHoldCleared(ctx context.Context, holdID string) (bool, error) {
	return a.Compliance.HoldCleared(ctx, holdID)
}

// HoldFunds takes the sender's money out of their wallet into their
// in-flight account. Not enough money is a non-retryable failure that
// happens before anything has moved, so there is nothing to compensate.
func (a *Activities) HoldFunds(ctx context.Context, input Input, q Quote) error {
	res, err := a.Wallet.Hold(ctx, input.UserID, key(input.TransferID, "fund", "hold"), q.Send)
	if err != nil {
		return err
	}
	if res.Settled {
		return nil
	}
	if res.Reason == "INSUFFICIENT_FUNDS" {
		return temporal.NewNonRetryableApplicationError("not enough money in the wallet", errTypeFunds, nil)
	}
	return temporal.NewNonRetryableApplicationError("wallet refused the hold: "+res.Reason, errTypePayIn, nil)
}

// PostLedgerEntryPayIn settles the hold in the ledger: the in-flight money
// becomes the amount held for conversion plus our fee.
func (a *Activities) PostLedgerEntryPayIn(ctx context.Context, input Input, q Quote) error {
	accts, err := a.resolveAccounts(ctx, input, q)
	if err != nil {
		return err
	}
	return a.post(ctx, txID(input.TransferID, "payin"), payInEntries(accts, input.TransferID, q))
}

// InitiatePayout delivers the recipient's money.
func (a *Activities) InitiatePayout(ctx context.Context, input Input, q Quote) (PartnerResult, error) {
	partnerID, recipientRef, err := parseRecipient(input.RecipientID)
	if err != nil {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError(err.Error(), errTypeInvalid, err)
	}
	// The payer and payee information is fetched here, at the moment it is
	// used, and handed straight to the partner: it must not be an activity
	// result or workflow input, or it would be written into Temporal's
	// history in the clear.
	travel, err := a.Compliance.GetTravelInformation(ctx, input.TransferID)
	if errors.Is(err, ErrTravelUnavailable) {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError("no payer and payee information is recorded for this transfer", errTypeMissingInfo, err)
	}
	if err != nil {
		return PartnerResult{}, err
	}
	began := time.Now()
	res, err := a.Partners.InitiatePayout(ctx, key(input.TransferID, "partner", "payout"), input.TransferID, partnerID, recipientRef, q.Receive, travel)
	if err != nil {
		observePayout(ctx, partnerID, outcomeError, time.Since(began))
		return PartnerResult{}, err
	}
	switch {
	case res.Succeeded:
		observePayout(ctx, partnerID, outcomeOK, time.Since(began))
	default:
		observePayout(ctx, partnerID, outcomeRefused, time.Since(began))
	}
	if !res.Succeeded && res.FailureCode == "MISSING_INFORMATION" {
		return PartnerResult{}, temporal.NewNonRetryableApplicationError("the payout partner needs more payer or payee information", errTypeMissingInfo, nil)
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
	return a.post(ctx, txID(input.TransferID, "payout"), payoutEntries(accts, input.TransferID, q))
}

// EmitTransferCompletedEvent is still a logging stub: publishing goes
// through the transactional outbox to Kafka, which no consumer reads
// yet (the chat and notifications services don't exist), so a real
// implementation would have nothing to deliver to.
func (a *Activities) EmitTransferCompletedEvent(ctx context.Context, input Input) error {
	countFinished(ctx, railOf(input.RecipientID), outcomeCompleted)
	activity.GetLogger(ctx).Info("stub: emit TransferCompleted event", "transfer_id", input.TransferID)
	a.notify(ctx, input, "TRANSFER_COMPLETED")
	return nil
}

// ReleaseFunds returns the held money from the sender's in-flight account to
// their wallet. It runs after any ledger reversal has put the money back in
// flight, and is idempotent on its key.
func (a *Activities) ReleaseFunds(ctx context.Context, input Input, q Quote) error {
	res, err := a.Wallet.Release(ctx, input.UserID, key(input.TransferID, "fund", "release"), q.Send)
	if err != nil {
		return err
	}
	if !res.Settled {
		return temporal.NewNonRetryableApplicationError("wallet refused the release: "+res.Reason, errTypePayIn, nil)
	}
	return nil
}

// PostReversalLedgerEntry posts the exact inverse of the pay-in entries.
func (a *Activities) PostReversalLedgerEntry(ctx context.Context, input Input, q Quote) error {
	accts, err := a.resolveAccounts(ctx, input, q)
	if err != nil {
		return err
	}
	return a.post(ctx, txID(input.TransferID, "reversal"), reversalEntries(accts, input.TransferID, q))
}

// EmitTransferFailedEvent is a logging stub for the same reason as
// EmitTransferCompletedEvent.
func (a *Activities) EmitTransferFailedEvent(ctx context.Context, input Input) error {
	countFinished(ctx, railOf(input.RecipientID), outcomeFailed)
	activity.GetLogger(ctx).Info("stub: emit TransferFailed event", "transfer_id", input.TransferID)
	a.notify(ctx, input, "TRANSFER_FAILED")
	return nil
}

// post sends one balanced posting to the ledger. A refusal on the ledger's
// own rules is final, so it is not retried.
func (a *Activities) post(ctx context.Context, transactionID string, entries []LedgerEntry) error {
	err := a.Ledger.PostEntries(ctx, transactionID, entries)
	if errors.Is(err, ErrLedgerRefused) {
		return temporal.NewNonRetryableApplicationError(err.Error(), errTypeLedger, err)
	}
	return err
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
		{&out.SenderInFlight, "user", "user:" + input.UserID, q.Send.Currency, "suspense"},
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
