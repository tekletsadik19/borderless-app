package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

// memKyc is an in-memory KycRecords.
type memKyc struct {
	mu         sync.Mutex
	applicants map[string]postgres.KycApplicant
	docs       map[string][]adapters.DocumentType
	submitted  map[string]bool
}

func newMemKyc() *memKyc {
	return &memKyc{applicants: map[string]postgres.KycApplicant{}, docs: map[string][]adapters.DocumentType{}, submitted: map[string]bool{}}
}

func (m *memKyc) InsertApplicant(_ context.Context, a postgres.KycApplicant) (postgres.KycApplicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.applicants {
		if existing.PartnerID == a.PartnerID && existing.UserID == a.UserID {
			return existing, nil
		}
	}
	m.applicants[a.ApplicantID] = a
	return a, nil
}

func (m *memKyc) ApplicantForUser(_ context.Context, partnerID, userID string) (postgres.KycApplicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.applicants {
		if a.PartnerID == partnerID && a.UserID == userID {
			return a, nil
		}
	}
	return postgres.KycApplicant{}, postgres.ErrNotFound
}

func (m *memKyc) Applicant(_ context.Context, id string) (postgres.KycApplicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.applicants[id]
	if !ok {
		return postgres.KycApplicant{}, postgres.ErrNotFound
	}
	return a, nil
}

func (m *memKyc) RecordDocument(_ context.Context, id string, t adapters.DocumentType, _ []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.docs[id] = append(m.docs[id], t)
	return nil
}

func (m *memKyc) UploadedDocumentTypes(_ context.Context, id string) ([]adapters.DocumentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.docs[id], nil
}

func (m *memKyc) RecordSubmission(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.submitted[id] = true
	return nil
}

func (m *memKyc) Submitted(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.submitted[id], nil
}

// modeStore configures every partner in one mode.
type modeStore struct {
	emptyStore
	mode adapters.Mode
}

func (m modeStore) GetMode(context.Context, string, string) (adapters.Mode, bool, error) {
	return m.mode, m.mode != "", nil
}

// fakeLive is a LiveKycVendor that records calls.
type fakeLive struct {
	mode      adapters.Mode
	created   int
	simulated []adapters.ReviewStatus
	review    adapters.Review
}

func (f *fakeLive) CreateApplicant(context.Context, adapters.ApplicantRequest) (adapters.Applicant, error) {
	f.created++
	return adapters.Applicant{ApplicantID: "live-1"}, nil
}

func (f *fakeLive) IssueSDKToken(context.Context, string) (adapters.SDKToken, error) {
	return adapters.SDKToken{Token: "_act-live", ExpiresAt: time.Unix(1_800_000_000, 0)}, nil
}

func (f *fakeLive) AddDocument(context.Context, adapters.DocumentUpload) error { return nil }
func (f *fakeLive) SubmitForReview(context.Context, string) error              { return nil }
func (f *fakeLive) GetReview(context.Context, string) (adapters.Review, error) {
	return f.review, nil
}
func (f *fakeLive) Mode() adapters.Mode { return f.mode }
func (f *fakeLive) SimulateReview(_ context.Context, _ string, s adapters.ReviewStatus, _ []string) error {
	f.simulated = append(f.simulated, s)
	return nil
}

func newKycServer(store registry.Store, live LiveKycVendor) (*Server, *memKyc) {
	records := newMemKyc()
	s := &Server{Registry: registry.New(store), RegistryStore: store, KycRecords: records, KycLive: live}
	s.KycSimulated = func(partnerID string) adapters.IdentityVerificationPort {
		a := simulated.NewKycAdapter(partnerID, store, records)
		a.Latency = simulated.LatencyProfile{Min: time.Millisecond, Max: 2 * time.Millisecond}
		a.NoBaselineFailures = true
		return a
	}
	return s, records
}

var jpeg = []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}

func TestKyc_SimulatedFlow(t *testing.T) {
	s, _ := newKycServer(emptyStore{}, nil)
	ctx := context.Background()

	created, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1", LastName: "Retry", DateOfBirth: "1990-01-02", CountryCode: "NL"})
	if err != nil || !created.GetSimulated() {
		t.Fatalf("create: %v, %v", created, err)
	}
	again, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1", LastName: "Tesfaye"})
	if err != nil || again.GetApplicantId() != created.GetApplicantId() {
		t.Fatalf("create is not idempotent per user: %v vs %v (%v)", again.GetApplicantId(), created.GetApplicantId(), err)
	}

	tok, err := s.IssueKycSdkToken(ctx, &partneradaptersv1.IssueKycSdkTokenRequest{PartnerId: "sumsub", UserId: "u1"})
	if err != nil || !tok.GetSimulated() || tok.GetToken() == "" {
		t.Fatalf("token: %v, %v", tok, err)
	}

	id := created.GetApplicantId()
	if _, err := s.SubmitKycApplicant(ctx, &partneradaptersv1.SubmitKycApplicantRequest{PartnerId: "sumsub", ApplicantId: id}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("submit without documents: %v", err)
	}
	for _, dt := range []partneradaptersv1.KycDocumentType{partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_PASSPORT, partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_SELFIE} {
		if _, err := s.UploadKycDocument(ctx, &partneradaptersv1.UploadKycDocumentRequest{PartnerId: "sumsub", ApplicantId: id, DocumentType: dt, CountryCode: "NL", Content: jpeg}); err != nil {
			t.Fatalf("upload %v: %v", dt, err)
		}
	}
	review, err := s.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: "sumsub", ApplicantId: id})
	if err != nil || review.GetStatus() != partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_INIT {
		t.Fatalf("review before submit: %v, %v", review, err)
	}
	if _, err := s.SubmitKycApplicant(ctx, &partneradaptersv1.SubmitKycApplicantRequest{PartnerId: "sumsub", ApplicantId: id}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	review, err = s.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: "sumsub", ApplicantId: id})
	if err != nil || review.GetStatus() != partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY || !review.GetSimulated() || len(review.GetRejectLabels()) == 0 {
		t.Fatalf("review: %v, %v", review, err)
	}

	if _, err := s.SimulateKycReview(ctx, &partneradaptersv1.SimulateKycReviewRequest{PartnerId: "sumsub", ApplicantId: id, Status: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("simulate on a simulated applicant: %v", err)
	}
}

func TestKyc_Validation(t *testing.T) {
	s, _ := newKycServer(emptyStore{}, nil)
	ctx := context.Background()
	created, _ := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"})
	id := created.GetApplicantId()

	for name, req := range map[string]*partneradaptersv1.CreateKycApplicantRequest{
		"no user":  {PartnerId: "sumsub"},
		"bad date": {PartnerId: "sumsub", UserId: "u2", DateOfBirth: "2/1/1990"},
		"bad cc":   {PartnerId: "sumsub", UserId: "u2", CountryCode: "NLD"},
	} {
		if _, err := s.CreateKycApplicant(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("create %s: %v", name, err)
		}
	}

	passport := partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_PASSPORT
	for name, req := range map[string]*partneradaptersv1.UploadKycDocumentRequest{
		"no type":  {PartnerId: "sumsub", ApplicantId: id, CountryCode: "NL", Content: jpeg},
		"empty":    {PartnerId: "sumsub", ApplicantId: id, DocumentType: passport, CountryCode: "NL"},
		"not jpeg": {PartnerId: "sumsub", ApplicantId: id, DocumentType: passport, CountryCode: "NL", Content: []byte("%PDF-1.7")},
		"too big":  {PartnerId: "sumsub", ApplicantId: id, DocumentType: passport, CountryCode: "NL", Content: append(append([]byte{}, jpeg...), make([]byte, MaxKycDocumentBytes)...)},
		"bad cc":   {PartnerId: "sumsub", ApplicantId: id, DocumentType: passport, CountryCode: "", Content: jpeg},
	} {
		if _, err := s.UploadKycDocument(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("upload %s: %v", name, err)
		}
	}

	if _, err := s.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: "sumsub", ApplicantId: "nope"}); status.Code(err) != codes.NotFound {
		t.Errorf("unknown applicant: %v", err)
	}
	if _, err := s.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: "onfido", ApplicantId: id}); status.Code(err) != codes.NotFound {
		t.Errorf("applicant under another partner: %v", err)
	}
}

func TestKyc_LiveModeNeedsMatchingCredentials(t *testing.T) {
	ctx := context.Background()
	req := &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"}

	s, _ := newKycServer(modeStore{mode: adapters.ModeLiveSandbox}, nil)
	if _, err := s.CreateKycApplicant(ctx, req); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("LIVE_SANDBOX without credentials: %v", err)
	}

	s, _ = newKycServer(modeStore{mode: adapters.ModeLiveProd}, &fakeLive{mode: adapters.ModeLiveSandbox})
	if _, err := s.CreateKycApplicant(ctx, req); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("LIVE_PROD with sandbox credentials: %v", err)
	}

	s, _ = newKycServer(modeStore{mode: adapters.ModeLiveSandbox}, &fakeLive{mode: adapters.ModeLiveSandbox})
	if _, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "onfido", UserId: "u1"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("live mode for a partner without an integration: %v", err)
	}
}

func TestKyc_LiveSandboxFlowAndSimulation(t *testing.T) {
	ctx := context.Background()
	live := &fakeLive{mode: adapters.ModeLiveSandbox, review: adapters.Review{Status: adapters.ReviewPending}}
	s, _ := newKycServer(modeStore{mode: adapters.ModeLiveSandbox}, live)

	created, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"})
	if err != nil || created.GetApplicantId() != "live-1" || created.GetSimulated() {
		t.Fatalf("create: %v, %v", created, err)
	}
	tok, err := s.IssueKycSdkToken(ctx, &partneradaptersv1.IssueKycSdkTokenRequest{PartnerId: "sumsub", UserId: "u1"})
	if err != nil || tok.GetToken() != "_act-live" || tok.GetExpiresAtUnix() != 1_800_000_000 || tok.GetSimulated() {
		t.Fatalf("token: %v, %v", tok, err)
	}
	review, err := s.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: "sumsub", ApplicantId: "live-1"})
	if err != nil || review.GetStatus() != partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_PENDING {
		t.Fatalf("review: %v, %v", review, err)
	}
	if _, err := s.SimulateKycReview(ctx, &partneradaptersv1.SimulateKycReviewRequest{PartnerId: "sumsub", ApplicantId: "live-1", Status: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY}); err != nil {
		t.Fatalf("simulate: %v", err)
	}
	if _, err := s.SimulateKycReview(ctx, &partneradaptersv1.SimulateKycReviewRequest{PartnerId: "sumsub", ApplicantId: "live-1", Status: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_ON_HOLD}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("simulate ON_HOLD: %v", err)
	}
	if len(live.simulated) != 1 || live.simulated[0] != adapters.ReviewRetry {
		t.Fatalf("simulated = %v", live.simulated)
	}
}

func TestKyc_SimulateRefusedInProduction(t *testing.T) {
	ctx := context.Background()
	live := &fakeLive{mode: adapters.ModeLiveProd}
	s, _ := newKycServer(modeStore{mode: adapters.ModeLiveProd}, live)
	if _, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.SimulateKycReview(ctx, &partneradaptersv1.SimulateKycReviewRequest{PartnerId: "sumsub", ApplicantId: "live-1", Status: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED})
	if status.Code(err) != codes.FailedPrecondition || len(live.simulated) != 0 {
		t.Fatalf("simulate in LIVE_PROD: %v", err)
	}
}

func TestKyc_SimulatedApplicantStaysSimulatedAfterGoingLive(t *testing.T) {
	ctx := context.Background()
	store := &switchableStore{}
	live := &fakeLive{mode: adapters.ModeLiveSandbox}
	s, records := newKycServer(store, live)
	created, _ := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"})
	store.mode = adapters.ModeLiveSandbox
	if _, err := s.SubmitKycApplicant(ctx, &partneradaptersv1.SubmitKycApplicantRequest{PartnerId: "sumsub", ApplicantId: created.GetApplicantId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("simulated applicant submitted to the simulator should fail for missing documents, got %v", err)
	}
	if live.created != 0 || len(records.applicants) != 1 {
		t.Fatalf("live vendor was used for a simulated applicant")
	}
}

type switchableStore struct {
	emptyStore
	mode adapters.Mode
}

func (s *switchableStore) GetMode(context.Context, string, string) (adapters.Mode, bool, error) {
	return s.mode, s.mode != "", nil
}
