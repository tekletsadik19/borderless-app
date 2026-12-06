// Package adapters defines the partner-integration ports (hexagonal
// architecture) that backend/services/partner-adapters implements —
// once per capability, not once per partner. Every implementation,
// simulated or real, satisfies the same interface, so nothing outside
// partner-adapters ever needs to know which partner, or whether the
// call is simulated, handled a given request.
//
// See docs/architecture/ARCHITECTURE.md "Adapter/simulator pattern".
package adapters

import (
	"context"
	"time"

	"github.com/borderless/backend/libs/tfr"
)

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
	// Travel is the payer and payee information that must accompany the
	// transfer (EU TFR 2023/1113), and Band the tier it was recorded for.
	// A partner refuses a payout without the information its band needs.
	Travel *tfr.Info
	Band   tfr.Band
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
	// FailureCode is set when Status is FAILED for a reason the caller
	// acts on: FailureMissingInformation.
	FailureCode string
}

// FailureMissingInformation is the FailureCode of a payout the partner
// refused for want of payer or payee information.
const FailureMissingInformation = "MISSING_INFORMATION"

// PayoutAdapter delivers funds to a recipient on the receiving side of
// the corridor. Implemented once per partner (telebirr, M-Pesa, Kacha,
// Yaya, bank) plus one simulated implementation.
type PayoutAdapter interface {
	InitiatePayout(ctx context.Context, req PayoutRequest) (PayoutResult, error)
	GetPayoutStatus(ctx context.Context, payoutID string) (PayoutStatus, error)
}

// AccountNameRequest asks a payout partner whose account this is.
type AccountNameRequest struct {
	PartnerID  string
	AccountRef string // normalized wallet number or bank account number
	BankCode   string // bank accounts only
}

// AccountNameResult is the partner's record for an account.
type AccountNameResult struct {
	Found     bool
	Name      string
	Simulated bool
}

// AccountNameResolver looks up the holder of a payout account before the
// first send, so the sender confirms who they are paying (the ETB-side
// counterpart of SEPA Verification of Payee). Implemented per payout
// partner, plus one simulated implementation.
type AccountNameResolver interface {
	ResolveAccountName(ctx context.Context, req AccountNameRequest) (AccountNameResult, error)
}

// StatementLine is one payout as the partner reports it.
type StatementLine struct {
	PartnerReference string // the partner's ID for the payout
	OurReference     string // the reference we sent: the transfer ID
	Amount           Money
	ValueDate        string // "YYYY-MM-DD"
}

// PayoutStatement is a partner's report of the payouts it settled on one
// value date, with the raw bytes exactly as received.
type PayoutStatement struct {
	Lines       []StatementLine
	Raw         []byte
	ContentType string
	Simulated   bool
}

// PayoutStatementSource fetches a payout partner's daily statement (an
// SFTP file or a reporting API for real partners).
type PayoutStatementSource interface {
	GetPayoutStatement(ctx context.Context, partnerID string, valueDate time.Time) (PayoutStatement, error)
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

// ReviewStatus is a KYC vendor's review of an applicant, normalized
// across vendors.
type ReviewStatus string

// ReviewStatus values an IdentityVerificationPort reports.
const (
	// ReviewInit: nothing submitted for review yet.
	ReviewInit ReviewStatus = "INIT"
	// ReviewPending: submitted, no decision yet.
	ReviewPending ReviewStatus = "PENDING"
	// ReviewApproved: identity confirmed (Sumsub GREEN).
	ReviewApproved ReviewStatus = "APPROVED"
	// ReviewRetry: not confirmed, the applicant may resubmit (RED, RETRY).
	ReviewRetry ReviewStatus = "RETRY"
	// ReviewRejected: not confirmed, final (RED, FINAL).
	ReviewRejected ReviewStatus = "REJECTED"
	// ReviewOnHold: a person at the vendor needs to look.
	ReviewOnHold ReviewStatus = "ON_HOLD"
)

// DocumentType is the kind of image uploaded for an applicant.
type DocumentType string

// DocumentType values.
const (
	DocumentPassport        DocumentType = "PASSPORT"
	DocumentIDCard          DocumentType = "ID_CARD"
	DocumentResidencePermit DocumentType = "RESIDENCE_PERMIT"
	DocumentSelfie          DocumentType = "SELFIE"
)

// ApplicantRequest creates the vendor-side record for one of our users.
type ApplicantRequest struct {
	UserID      string // our user ID; the vendor's external user ID
	FirstName   string
	LastName    string
	DateOfBirth string // "YYYY-MM-DD"
	CountryCode string // ISO 3166-1 alpha-2
}

// Applicant is the vendor's record of a user under verification.
type Applicant struct {
	ApplicantID string
	Simulated   bool
}

// SDKToken lets the vendor's mobile SDK act for one user, briefly.
type SDKToken struct {
	Token     string
	ExpiresAt time.Time
	Simulated bool
}

// DocumentUpload is one image for an applicant.
type DocumentUpload struct {
	ApplicantID string
	Type        DocumentType
	CountryCode string // issuing country, ISO 3166-1 alpha-2
	Content     []byte // JPEG
}

// Review is the vendor's current review of an applicant.
type Review struct {
	Status       ReviewStatus
	RejectLabels []string
	Simulated    bool
}

// IdentityVerificationPort is the KYC vendor boundary (Sumsub, with
// Onfido as a qualified backup — see ARCHITECTURE.md §KYC vendor).
//
// A vendor reviews asynchronously: SubmitForReview starts a review, and
// GetReview reports it (the vendor's webhook only says "look again").
type IdentityVerificationPort interface {
	// CreateApplicant creates the vendor-side applicant for a user.
	CreateApplicant(ctx context.Context, req ApplicantRequest) (Applicant, error)
	// IssueSDKToken returns an access token for the vendor's mobile SDK.
	IssueSDKToken(ctx context.Context, userID string) (SDKToken, error)
	// AddDocument uploads one document image or selfie.
	AddDocument(ctx context.Context, doc DocumentUpload) error
	// SubmitForReview asks the vendor to review what was uploaded.
	SubmitForReview(ctx context.Context, applicantID string) error
	// GetReview reports the vendor's current review.
	GetReview(ctx context.Context, applicantID string) (Review, error)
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

// YieldRequest describes moving money into or out of the yield partner
// that backs Savings. Used for both deposits and redemptions.
type YieldRequest struct {
	IdempotencyKey string
	PartnerID      string
	Amount         Money
}

// YieldStatus is the lifecycle state of a YieldRequest.
type YieldStatus string

// YieldStatus values a YieldAdapter reports.
const (
	YieldStatusPending YieldStatus = "PENDING"
	YieldStatusSettled YieldStatus = "SETTLED"
	YieldStatusFailed  YieldStatus = "FAILED"
)

// YieldResult is what a YieldAdapter returns for Deposit and Redeem.
type YieldResult struct {
	YieldID   string
	Status    YieldStatus
	Simulated bool
}

// YieldRate is the partner's current variable rate. It is a quote, not
// a promise — callers must show it as variable and as of AsOfUnix.
type YieldRate struct {
	// AnnualBasisPoints is the annual rate in basis points (300 = 3.00%).
	AnnualBasisPoints int32
	Currency          string // ISO 4217
	AsOfUnix          int64
	Simulated         bool
}

// YieldAdapter is the boundary to the regulated yield partner (money
// market fund, partner bank savings product) behind Savings.
// Implemented once per partner plus one simulated implementation.
type YieldAdapter interface {
	Deposit(ctx context.Context, req YieldRequest) (YieldResult, error)
	Redeem(ctx context.Context, req YieldRequest) (YieldResult, error)
	// GetBalance returns the partner-side balance for partnerID in
	// currency; reconciliation compares it with the ledger.
	GetBalance(ctx context.Context, partnerID, currency string) (Money, error)
	GetRate(ctx context.Context, partnerID, currency string) (YieldRate, error)
}
