// Package adapters defines the partner-integration ports (hexagonal
// architecture) that backend/services/partner-adapters implements —
// once per capability, not once per partner. Every implementation,
// simulated or real, satisfies the same interface, so nothing outside
// partner-adapters ever needs to know which partner, or whether the
// call is simulated, handled a given request.
//
// See docs/architecture/ARCHITECTURE.md "Adapter/simulator pattern".
package adapters

import "context"

// Mode selects whether a capability's calls are simulated or hit a real
// partner. Resolved per (capability, partner) pair by the adapter
// registry, driven by config/feature flags — never hardcoded.
type Mode string

// Adapter modes, in the order a partner integration moves through
// them: build and demo against the simulator, validate against the
// partner's sandbox, then go live.
const (
	ModeSimulated   Mode = "SIMULATED"
	ModeLiveSandbox Mode = "LIVE_SANDBOX"
	ModeLiveProd    Mode = "LIVE_PROD"
)

// Money is an integer amount in minor units (e.g. cents), never a float.
type Money struct {
	AmountMinorUnits int64
	Currency         string // ISO 4217
}

// PayoutRequest describes a payout to a recipient's wallet or bank
// account on the Ethiopian side (telebirr, M-Pesa, Kacha, Yaya, bank).
type PayoutRequest struct {
	IdempotencyKey string
	TransferID     string
	PartnerID      string
	RecipientRef   string
	Amount         Money
}

// PayoutStatus is the lifecycle state of a PayoutRequest.
type PayoutStatus string

// PayoutStatus values a PayoutAdapter reports.
const (
	PayoutStatusPending PayoutStatus = "PENDING"
	PayoutStatusPaid    PayoutStatus = "PAID"
	PayoutStatusFailed  PayoutStatus = "FAILED"
)

// PayoutResult is what a PayoutAdapter returns for InitiatePayout.
type PayoutResult struct {
	PayoutID  string
	Status    PayoutStatus
	Simulated bool
}

// PayoutAdapter delivers funds to a recipient on the receiving side of
// the corridor. Implemented once per partner (telebirr, M-Pesa, Kacha,
// Yaya, bank) plus one simulated implementation.
type PayoutAdapter interface {
	InitiatePayout(ctx context.Context, req PayoutRequest) (PayoutResult, error)
	GetPayoutStatus(ctx context.Context, payoutID string) (PayoutStatus, error)
}

// PayInRequest describes funds coming in from the sender on the EU side
// (SEPA Instant, card, bank transfer).
type PayInRequest struct {
	IdempotencyKey string
	TransferID     string
	PartnerID      string
	Amount         Money
}

// PayInStatus is the lifecycle state of a PayInRequest.
type PayInStatus string

// PayInStatus values a PayInAdapter reports.
const (
	PayInStatusPending PayInStatus = "PENDING"
	PayInStatusSettled PayInStatus = "SETTLED"
	PayInStatusFailed  PayInStatus = "FAILED"
)

// PayInResult is what a PayInAdapter returns for InitiatePayIn.
type PayInResult struct {
	PayInID   string
	Status    PayInStatus
	Simulated bool
}

// PayInAdapter collects funds from the sender.
type PayInAdapter interface {
	InitiatePayIn(ctx context.Context, req PayInRequest) (PayInResult, error)
	GetPayInStatus(ctx context.Context, payInID string) (PayInStatus, error)
}

// VerificationOutcome is the result of a KYC identity verification check.
type VerificationOutcome string

// VerificationOutcome values an IdentityVerificationPort reports.
const (
	VerificationApproved     VerificationOutcome = "APPROVED"
	VerificationRejected     VerificationOutcome = "REJECTED"
	VerificationManualReview VerificationOutcome = "MANUAL_REVIEW"
)

// VerificationRequest is submitted to an IdentityVerificationPort.
type VerificationRequest struct {
	UserID       string
	DocumentRefs []string // opaque references to uploaded ID/selfie objects
}

// VerificationResult is what an IdentityVerificationPort returns for
// SubmitVerification.
type VerificationResult struct {
	VerificationID string
	Outcome        VerificationOutcome
	Simulated      bool
}

// IdentityVerificationPort is the KYC vendor boundary (Sumsub, with
// Onfido as a qualified backup — see ARCHITECTURE.md §KYC vendor).
type IdentityVerificationPort interface {
	SubmitVerification(ctx context.Context, req VerificationRequest) (VerificationResult, error)
}

// BillPaymentRequest is submitted to a BillerAdapter.
type BillPaymentRequest struct {
	IdempotencyKey string
	BillerID       string
	AccountRef     string // e.g. student ID, hospital invoice number, meter number
	Amount         Money
}

// BillPaymentResult is what a BillerAdapter returns for PayBill.
type BillPaymentResult struct {
	PaymentID string
	Status    PayoutStatus
	Simulated bool
}

// BillerAdapter pays a school, hospital, utility or airtime provider
// directly on the recipient's behalf.
type BillerAdapter interface {
	PayBill(ctx context.Context, req BillPaymentRequest) (BillPaymentResult, error)
}
