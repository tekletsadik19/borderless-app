package simulated

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// ErrIncomplete is returned when an applicant is submitted for review
// without both a document image and a selfie — what a real vendor refuses
// too.
var ErrIncomplete = errors.New("simulated: a document image and a selfie are required before review")

// ErrUnknownApplicant is returned for an applicant ID the simulated
// vendor never issued.
var ErrUnknownApplicant = errors.New("simulated: unknown applicant")

// simulatedApplicantPrefix starts every applicant ID the simulated vendor
// issues. The review the applicant will get is encoded right after it, so
// the simulator stays stateless and stores no personal data: the outcome
// is decided once, from the applicant's last name, when it is created.
const simulatedApplicantPrefix = "sim-"

// SimulatedAnswer is the review the simulated vendor gives an applicant
// once submitted, chosen by last name the same way the iOS StubKycClient
// does: "Review" goes on hold, "Reject" is rejected for good, "Retry" may
// try again, anyone else is approved.
func SimulatedAnswer(lastName string) adapters.ReviewStatus {
	switch strings.ToLower(strings.TrimSpace(lastName)) {
	case "review":
		return adapters.ReviewOnHold
	case "reject":
		return adapters.ReviewRejected
	case "retry":
		return adapters.ReviewRetry
	default:
		return adapters.ReviewApproved
	}
}

// IsSimulatedApplicant reports whether the simulated vendor issued id.
func IsSimulatedApplicant(id string) bool {
	_, ok := answerOf(id)
	return ok
}

func answerOf(applicantID string) (adapters.ReviewStatus, bool) {
	rest, ok := strings.CutPrefix(applicantID, simulatedApplicantPrefix)
	if !ok {
		return "", false
	}
	code, _, ok := strings.Cut(rest, "-")
	if !ok {
		return "", false
	}
	for _, s := range []adapters.ReviewStatus{adapters.ReviewApproved, adapters.ReviewRetry, adapters.ReviewRejected, adapters.ReviewOnHold} {
		if strings.EqualFold(code, strings.ReplaceAll(string(s), "_", "")) {
			return s, true
		}
	}
	return "", false
}

// KycRecords is what the simulated vendor needs to know about an
// applicant beyond its ID: which images were uploaded and whether it was
// submitted. The server keeps these records for every vendor.
type KycRecords interface {
	UploadedDocumentTypes(ctx context.Context, applicantID string) ([]adapters.DocumentType, error)
	Submitted(ctx context.Context, applicantID string) (bool, error)
}

// KycAdapter is the simulated adapters.IdentityVerificationPort. Forced
// scenarios (capability KYC, target the applicant or user ID) apply: DOWN
// makes every call fail as unreachable, DECLINED rejects the review, and
// DELAYED slows calls down.
type KycAdapter struct {
	PartnerID string
	Registry  registry.Store
	Records   KycRecords
	Latency   LatencyProfile
	// TokenTTL is how long an SDK token lasts (default 10 minutes).
	TokenTTL time.Duration
	Now      func() time.Time
	// NoBaselineFailures: see PayInAdapter.
	NoBaselineFailures bool
}

// NewKycAdapter returns a KycAdapter with a short latency.
func NewKycAdapter(partnerID string, store registry.Store, records KycRecords) *KycAdapter {
	return &KycAdapter{
		PartnerID: partnerID, Registry: store, Records: records,
		Latency: LatencyProfile{Min: 100 * time.Millisecond, Max: 400 * time.Millisecond},
	}
}

var _ adapters.IdentityVerificationPort = (*KycAdapter)(nil)

func (a *KycAdapter) resolve(ctx context.Context, target string) error {
	return resolveOutcomeRate(ctx, a.Registry, registry.CapabilityKYC, a.PartnerID, target, a.Latency, baselineRate(a.NoBaselineFailures))
}

// CreateApplicant implements adapters.IdentityVerificationPort.
func (a *KycAdapter) CreateApplicant(ctx context.Context, req adapters.ApplicantRequest) (adapters.Applicant, error) {
	if err := a.resolve(ctx, req.UserID); err != nil {
		return adapters.Applicant{}, err
	}
	answer := strings.ToLower(strings.ReplaceAll(string(SimulatedAnswer(req.LastName)), "_", ""))
	return adapters.Applicant{ApplicantID: fmt.Sprintf("%s%s-%s", simulatedApplicantPrefix, answer, uuid.NewString()), Simulated: true}, nil
}

// IssueSDKToken implements adapters.IdentityVerificationPort. The token
// is clearly not a real vendor token: the app must not open a vendor SDK
// with it.
func (a *KycAdapter) IssueSDKToken(ctx context.Context, userID string) (adapters.SDKToken, error) {
	if err := a.resolve(ctx, userID); err != nil {
		return adapters.SDKToken{}, err
	}
	ttl := a.TokenTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	return adapters.SDKToken{Token: "simulated-" + uuid.NewString(), ExpiresAt: now().Add(ttl), Simulated: true}, nil
}

// AddDocument implements adapters.IdentityVerificationPort. The image is
// discarded; only its arrival matters.
func (a *KycAdapter) AddDocument(ctx context.Context, doc adapters.DocumentUpload) error {
	if !IsSimulatedApplicant(doc.ApplicantID) {
		return ErrUnknownApplicant
	}
	return a.resolve(ctx, doc.ApplicantID)
}

// SubmitForReview implements adapters.IdentityVerificationPort.
func (a *KycAdapter) SubmitForReview(ctx context.Context, applicantID string) error {
	if !IsSimulatedApplicant(applicantID) {
		return ErrUnknownApplicant
	}
	if err := a.resolve(ctx, applicantID); err != nil {
		return err
	}
	types, err := a.Records.UploadedDocumentTypes(ctx, applicantID)
	if err != nil {
		return err
	}
	hasSelfie := slices.Contains(types, adapters.DocumentSelfie)
	hasDocument := slices.ContainsFunc(types, func(t adapters.DocumentType) bool { return t != adapters.DocumentSelfie })
	if !hasSelfie || !hasDocument {
		return ErrIncomplete
	}
	return nil
}

// GetReview implements adapters.IdentityVerificationPort: INIT until
// submitted, then the answer chosen at creation (or REJECTED when a
// DECLINED scenario is forced).
func (a *KycAdapter) GetReview(ctx context.Context, applicantID string) (adapters.Review, error) {
	answer, ok := answerOf(applicantID)
	if !ok {
		return adapters.Review{}, ErrUnknownApplicant
	}
	err := a.resolve(ctx, applicantID)
	switch {
	case errors.Is(err, ErrDeclined):
		answer = adapters.ReviewRejected
	case err != nil:
		return adapters.Review{}, err
	}
	submitted, err := a.Records.Submitted(ctx, applicantID)
	if err != nil {
		return adapters.Review{}, err
	}
	if !submitted {
		return adapters.Review{Status: adapters.ReviewInit, Simulated: true}, nil
	}
	review := adapters.Review{Status: answer, Simulated: true}
	switch answer {
	case adapters.ReviewRetry:
		review.RejectLabels = []string{"UNSATISFACTORY_PHOTOS"}
	case adapters.ReviewRejected:
		review.RejectLabels = []string{"FORGERY"}
	}
	return review, nil
}
