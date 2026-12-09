package saga

import (
	"context"
	"errors"
)

// ErrLedgerRefused is returned by LedgerClient.PostEntries when the ledger
// refuses a posting on its rules (a guarded debit would overdraw). It will
// not change on retry.
var ErrLedgerRefused = errors.New("ledger refused the posting")

// ErrTravelUnavailable is returned by ComplianceClient.GetTravelInformation
// when the transfer has no readable record. It will not change on retry.
var ErrTravelUnavailable = errors.New("travel information unavailable")

// QuotesClient reads locked quotes from quotes-fx.
type QuotesClient interface {
	GetLockedQuote(ctx context.Context, quoteID string) (Quote, error)
}

// ComplianceClient runs and polls compliance checks.
type ComplianceClient interface {
	// recipientID and recipientName are the saved recipient a payout goes
	// to (empty when there is none), so compliance can screen them, and
	// payeeAccount is the payout account ("<partner>:<account_ref>"), so it
	// can record the payer and payee information the payout must carry.
	CheckTransfer(ctx context.Context, transferID, userID, deviceID, sessionID string, amount Money, recipientID, recipientName, payeeAccount string) (ComplianceCheck, error)
	// GetTravelInformation returns the record compliance made when it
	// checked the transfer. ErrTravelUnavailable when there is none or it
	// can no longer be read.
	GetTravelInformation(ctx context.Context, transferID string) (TravelInformation, error)
	// HoldCleared reports whether a previously returned hold has been
	// cleared by an operator.
	HoldCleared(ctx context.Context, holdID string) (bool, error)
}

// WalletResult is the outcome of a wallet move.
type WalletResult struct {
	Settled bool
	// Reason is a stable code when the move was refused, e.g. "INSUFFICIENT_FUNDS".
	Reason string
}

// WalletClient moves a sender's own money between their wallet and their
// in-flight account. The wallet service owns user balances; the saga never
// debits a wallet any other way. Both calls are idempotent on key.
type WalletClient interface {
	// Hold takes amount out of the wallet into the user's in-flight account.
	// A refusal (not enough money) is a result, not an error; an error means
	// the call itself failed and is safe to retry.
	Hold(ctx context.Context, userID, key string, amount Money) (WalletResult, error)
	// Release returns amount from the in-flight account to the wallet.
	Release(ctx context.Context, userID, key string, amount Money) (WalletResult, error)
}

// PartnersClient calls partner-adapters. A partner declining is
// reported as PartnerResult{Succeeded: false}, not an error; an error
// means the call itself failed and is safe to retry (the idempotency
// key makes retries return the original result).
type PartnersClient interface {
	InitiatePayout(ctx context.Context, idempotencyKey, transferID, partnerID, recipientRef string, amount Money, travel TravelInformation) (PartnerResult, error)
}

// NotifierClient tells the sender how their transfer ended. It is optional
// and best-effort: a failure here never affects the transfer.
type NotifierClient interface {
	Notify(ctx context.Context, eventID, userID, kind string, params map[string]string) error
}

// LedgerClient posts to the ledger service.
type LedgerClient interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	PostEntries(ctx context.Context, transactionID string, entries []LedgerEntry) error
}
