// Package saga implements the transfer saga as a Temporal workflow —
// see docs/architecture/ARCHITECTURE.md "Transfer saga (Temporal)" for
// the seven-step shape this package follows step for step.
//
// This is the Phase 1 skeleton (GitHub issue #6): every activity is a
// logging-only stub. No real quote, compliance, partner-adapter, or
// ledger call happens yet — those land in Phase 2 once each of those
// services exists, at which point only the activity *bodies* change,
// not the workflow's shape or this package's exported API.
package saga

// Input starts a TransferWorkflow. IdempotencyKey doubles as the
// Temporal workflow ID (see internal/server), so starting a transfer
// twice with the same key attaches to the same workflow execution
// instead of starting a second one.
type Input struct {
	TransferID     string
	IdempotencyKey string
	QuoteID        string
	RecipientID    string
	Purpose        string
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
)

// State is what the workflow's query handler (see QueryGetState in
// workflow.go) returns — a snapshot GetTransfer and
// StreamTransferStatus poll to back the mobile live tracker.
type State struct {
	Status                   Status
	PlainLanguageStatus      string
	PlainLanguageDetail      string
	HumanEscalationAvailable bool
}

// QueryGetState is the query handler name registered by
// TransferWorkflow — internal/server queries workflows by this name,
// never a magic string duplicated in multiple places.
const QueryGetState = "getState"
