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
	// RecipientID is the payout target, "<partner>:<account_ref>", e.g.
	// "telebirr:911000000". The server derives it from the sender's
	// saved recipient; clients never supply it directly.
	RecipientID string
	// SavedRecipientID is the recipients-service ID the sender chose, and
	// RecipientName the name the payout partner had on record when it was
	// saved. Both are snapshotted at creation so the transfer's record of
	// who was paid never changes, even if the recipient is later renamed
	// or removed. Empty for transfers started before they existed.
	SavedRecipientID string
	RecipientName    string
	Purpose          string
	// UserID is the sender. Until identity-auth issues real sessions
	// (issue #14) the gRPC layer takes it from request metadata.
	UserID string
	// Authenticated identity context used by compliance fraud controls.
	DeviceID  string
	SessionID string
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
	// Refused: the transfer may not go ahead as it stands (for example the
	// payer is not verified); Reason says why in plain language and
	// RefusalCode is the stable code. Nothing is held for review.
	Refused          bool
	RefusalCode      string
	Held             bool
	HoldID           string
	Reason           string
	EstimatedClearBy string
}

// TravelInformation is the payer and payee information that must
// accompany a payout (EU TFR 2023/1113). It is personal data: it exists
// only inside the payout activity, between compliance and the partner. It
// is never an activity result or workflow input, so it never enters
// Temporal's history, and it is never logged.
type TravelInformation struct {
	// Band is "BELOW_THRESHOLD" or "AT_OR_ABOVE_THRESHOLD".
	Band                  string
	Amount                Money
	PayerName             string
	PayerCustomerID       string
	PayerAccount          string
	PayerDateOfBirth      string
	PayerCountry          string
	PayerIdentityVerified bool
	PayeeName             string
	PayeeAccount          string
}

// PartnerResult is the outcome of a pay-in or payout attempt.
type PartnerResult struct {
	ID        string
	Succeeded bool
	// FailureCode is "MISSING_INFORMATION" when the partner refused the
	// payout for want of payer or payee information.
	FailureCode   string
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
	SavedRecipientID         string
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
