// Package saga implements the transfer saga as a Temporal workflow —
// see docs/architecture/ARCHITECTURE.md "Transfer saga (Temporal)" for
// the seven-step shape this package follows step for step.
//
// Phase 2 (GitHub issue #12): the quote, compliance, pay-in, payout and
// ledger steps make real calls through the client interfaces in
// clients.go (backed by gRPC adapters in internal/clients). Only
// EmitTransferCompletedEvent/EmitTransferFailedEvent and RefundPayIn
// remain logging-only stubs — see activities.go for why.
package saga

import "time"

// Input starts a TransferWorkflow. IdempotencyKey doubles as the
// Temporal workflow ID (see internal/server), so starting a transfer
// twice with the same key attaches to the same workflow execution
// instead of starting a second one.
type Input struct {
	TransferID     string
	IdempotencyKey string
	QuoteID        string
	// RecipientID is "<partner>:<account_ref>", e.g.
	// "telebirr:+251911000000". A stand-in until a recipients service
	// exists to resolve a saved-recipient ID to a rail and account.
	RecipientID string
	Purpose     string
	// UserID is the sender. Until identity-auth issues real sessions
	// (issue #14) the gRPC layer takes it from request metadata.
	UserID string
}

// Money is an amount in minor units, never a float.
type Money struct {
	AmountMinorUnits int64
	Currency         string
}

// Quote is the locked, immutable quote a transfer is charged against.
type Quote struct {
	ID           string
	Send         Money
	Fee          Money
	ExchangeRate float64
	Receive      Money
}

// ComplianceCheck is the outcome of the compliance step.
type ComplianceCheck struct {
	Held             bool
	HoldID           string
	Reason           string
	EstimatedClearBy string
}

// PartnerResult is the outcome of a pay-in or payout attempt.
type PartnerResult struct {
	ID            string
	Succeeded     bool
	FailureReason string
	Simulated     bool
}

// LedgerEntry is one leg posted to the ledger.
type LedgerEntry struct {
	AccountID string
	Amount    Money
	Debit     bool
	// RequireSufficientFunds makes the ledger refuse a debit that would
	// take the account below zero.
	RequireSufficientFunds bool
	IdempotencyKey         string
}

// Status mirrors transfersv1.Status — duplicated here rather than
// imported from backend/gen/go so this package has zero dependency on
// the proto layer and stays testable/reusable independent of the gRPC
// surface. internal/server is responsible for mapping between the two.
type Status string

// Status values, one per saga step.
const (
	StatusQuoteReserved    Status = "STATUS_QUOTE_RESERVED"
	StatusComplianceReview Status = "STATUS_COMPLIANCE_REVIEW"
	StatusPayInPending     Status = "STATUS_PAY_IN_PENDING"
	StatusPayInSettled     Status = "STATUS_PAY_IN_SETTLED"
	StatusPayoutPending    Status = "STATUS_PAYOUT_PENDING"
	StatusCompleted        Status = "STATUS_COMPLETED"
	StatusFailed           Status = "STATUS_FAILED"
	// StatusCancelled: the sender stopped it before any money moved.
	StatusCancelled Status = "STATUS_CANCELLED"
	// StatusRefunded: the sender stopped it after the money was taken, and it was returned.
	StatusRefunded Status = "STATUS_REFUNDED"
)

// State is what the workflow's query handler (see QueryGetState in
// workflow.go) returns — a snapshot GetTransfer and
// StreamTransferStatus poll to back the mobile live tracker.
type State struct {
	// StartedAt, RecipientID and the amounts let GetTransfer and
	// ListTransfers describe the transfer without another lookup. The
	// amounts are set once the quote is reserved.
	StartedAt                time.Time
	RecipientID              string
	Send, Receive            Money
	Status                   Status
	PlainLanguageStatus      string
	PlainLanguageDetail      string
	HumanEscalationAvailable bool
}

// UpdateCancel is the name of the workflow update that asks the saga to stop
// and give back what it took. It is an update, not a signal, because the
// sender must be told right away whether it was too late.
const UpdateCancel = "cancel"

// CancelResult is the saga's answer to UpdateCancel.
type CancelResult struct {
	// Accepted: the saga will not pay the recipient and is giving the money back.
	Accepted bool
	// Reason is a stable code when refused: "PAYOUT_STARTED".
	Reason string
}

// ReasonPayoutStarted is why a cancel was refused: the recipient is being
// paid, which cannot be taken back.
const ReasonPayoutStarted = "PAYOUT_STARTED"

// QueryGetState is the query handler name registered by
// TransferWorkflow — internal/server queries workflows by this name,
// never a magic string duplicated in multiple places.
const QueryGetState = "getState"
