package saga

import "context"

// QuotesClient reads locked quotes from quotes-fx.
type QuotesClient interface {
	GetLockedQuote(ctx context.Context, quoteID string) (Quote, error)
}

// ComplianceClient runs and polls compliance checks.
type ComplianceClient interface {
	CheckTransfer(ctx context.Context, transferID, userID string, amount Money) (ComplianceCheck, error)
	// HoldCleared reports whether a previously returned hold has been
	// cleared by an operator.
	HoldCleared(ctx context.Context, holdID string) (bool, error)
}

// PartnersClient calls partner-adapters. A partner declining is
// reported as PartnerResult{Succeeded: false}, not an error; an error
// means the call itself failed and is safe to retry (the idempotency
// key makes retries return the original result).
type PartnersClient interface {
	InitiatePayIn(ctx context.Context, idempotencyKey, transferID, partnerID string, amount Money) (PartnerResult, error)
	InitiatePayout(ctx context.Context, idempotencyKey, transferID, partnerID, recipientRef string, amount Money) (PartnerResult, error)
}

// LedgerClient posts to the ledger service.
type LedgerClient interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	PostEntries(ctx context.Context, transactionID string, entries []LedgerEntry) error
}
