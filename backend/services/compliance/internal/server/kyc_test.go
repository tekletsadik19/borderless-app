package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// store is a minimal in-memory kyc.Store.
type store struct {
	mu         sync.Mutex
	applicants map[string]kyc.Applicant
	sessions   map[string]kyc.Session
	history    map[string][]kyc.Transition
}

func newStore() *store {
	return &store{applicants: map[string]kyc.Applicant{}, sessions: map[string]kyc.Session{}, history: map[string][]kyc.Transition{}}
}

func (m *store) Applicant(_ context.Context, u string) (kyc.Applicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.applicants[u]; ok {
		return a, nil
	}
	return kyc.Applicant{}, kyc.ErrNotFound
}

func (m *store) CreateApplicant(_ context.Context, a kyc.Applicant) (kyc.Applicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applicants[a.UserID] = a
	return a, nil
}

func (m *store) CreateSession(_ context.Context, s kyc.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	return nil
}

func (m *store) Session(_ context.Context, id string) (kyc.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok {
		return s, nil
	}
	return kyc.Session{}, kyc.ErrNotFound
}

func (m *store) Latest(_ context.Context, u string) (kyc.Transition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.history[u]
	if len(h) == 0 {
		return kyc.Transition{}, kyc.ErrNotFound
	}
	return h[len(h)-1], nil
}

func (m *store) Append(_ context.Context, t kyc.Transition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, prev := range m.history[t.UserID] {
		if t.EventKey != "" && prev.EventKey == t.EventKey {
			return kyc.ErrDuplicateEvent
		}
	}
	m.history[t.UserID] = append(m.history[t.UserID], t)
	return nil
}

// vendor approves everything once submitted.
type vendor struct{ submitted bool }

func (v *vendor) CreateApplicant(_ context.Context, r adapters.ApplicantRequest) (adapters.Applicant, error) {
	return adapters.Applicant{ApplicantID: "app-" + r.UserID, Simulated: true}, nil
}

func (v *vendor) IssueSDKToken(context.Context, string) (adapters.SDKToken, error) {
	return adapters.SDKToken{Token: "tok", ExpiresAt: time.Unix(1_900_000_000, 0)}, nil
}
func (v *vendor) AddDocument(context.Context, adapters.DocumentUpload) error { return nil }
func (v *vendor) SubmitForReview(context.Context, string) error {
	v.submitted = true
	return nil
}

func (v *vendor) GetReview(context.Context, string) (adapters.Review, error) {
	if !v.submitted {
		return adapters.Review{Status: adapters.ReviewInit, Simulated: true}, nil
	}
	return adapters.Review{Status: adapters.ReviewApproved, Simulated: true}, nil
}

func newKycServers() (*KycServer, *Server) {
	svc := &kyc.Service{Store: newStore(), Vendor: &vendor{}, PartnerID: "sumsub", NewID: func() string { return "sess-1" }, Now: time.Now}
	return &KycServer{Svc: svc}, &Server{Kyc: svc}
}

func asUser(id string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", id))
}

var applicant = &kycv1.Applicant{FirstName: "Selam", LastName: "Tesfaye", BirthYear: 1990, BirthMonth: 4, BirthDay: 2, CountryCode: "NL"}

func TestKycServer_Flow(t *testing.T) {
	s, internal := newKycServers()
	ctx := asUser("u1")

	got, err := s.GetVerificationStatus(ctx, &kycv1.GetVerificationStatusRequest{})
	if err != nil || got.GetStatus().GetState() != kycv1.VerificationState_VERIFICATION_STATE_NOT_STARTED || !got.GetStatus().GetCanStart() {
		t.Fatalf("initial status: %v, %v", got, err)
	}
	start, err := s.StartVerification(ctx, &kycv1.StartVerificationRequest{DocumentType: kycv1.DocumentType_DOCUMENT_TYPE_PASSPORT, Applicant: applicant})
	if err != nil || start.GetVerificationId() != "sess-1" || start.GetSdkAccessToken() != "tok" || start.GetSdkTokenExpiresAtUnix() != 1_900_000_000 ||
		start.GetStatus().GetState() != kycv1.VerificationState_VERIFICATION_STATE_PENDING {
		t.Fatalf("start: %v, %v", start, err)
	}
	for _, p := range []kycv1.PhotoKind{kycv1.PhotoKind_PHOTO_KIND_DOCUMENT_FRONT, kycv1.PhotoKind_PHOTO_KIND_SELFIE} {
		if _, err := s.UploadDocument(ctx, &kycv1.UploadDocumentRequest{VerificationId: "sess-1", Photo: p, Jpeg: []byte{0xff, 0xd8, 0xff, 0}}); err != nil {
			t.Fatalf("upload %v: %v", p, err)
		}
	}
	sub, err := s.SubmitVerification(ctx, &kycv1.SubmitVerificationRequest{VerificationId: "sess-1"})
	if err != nil || sub.GetStatus().GetState() != kycv1.VerificationState_VERIFICATION_STATE_VERIFIED || !sub.GetStatus().GetSimulated() || sub.GetStatus().GetUpdatedAtUnix() == 0 {
		t.Fatalf("submit: %v, %v", sub, err)
	}

	internalStatus, err := internal.GetKycStatus(context.Background(), &compliancev1.GetKycStatusRequest{UserId: "u1"})
	if err != nil || internalStatus.GetState() != kycv1.VerificationState_VERIFICATION_STATE_VERIFIED {
		t.Fatalf("internal status: %v, %v", internalStatus, err)
	}
	other, err := internal.GetKycStatus(context.Background(), &compliancev1.GetKycStatusRequest{UserId: "u2"})
	if err != nil || other.GetState() != kycv1.VerificationState_VERIFICATION_STATE_NOT_STARTED {
		t.Fatalf("unknown user status: %v, %v", other, err)
	}
}

func TestKycServer_ErrorsAndAuth(t *testing.T) {
	s, _ := newKycServers()
	if _, err := s.GetVerificationStatus(context.Background(), &kycv1.GetVerificationStatusRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no user: %v", err)
	}
	s.AllowDemoUser = true
	if _, err := s.GetVerificationStatus(context.Background(), &kycv1.GetVerificationStatusRequest{}); err != nil {
		t.Fatalf("demo user: %v", err)
	}

	ctx := asUser("u1")
	if _, err := s.StartVerification(ctx, &kycv1.StartVerificationRequest{Applicant: applicant}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("no document type: %v", err)
	}
	if _, err := s.UploadDocument(ctx, &kycv1.UploadDocumentRequest{VerificationId: "nope", Photo: kycv1.PhotoKind_PHOTO_KIND_SELFIE, Jpeg: []byte{0xff, 0xd8, 0xff}}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown session: %v", err)
	}
	if _, err := s.StartVerification(ctx, &kycv1.StartVerificationRequest{DocumentType: kycv1.DocumentType_DOCUMENT_TYPE_ID_CARD, Applicant: applicant}); err != nil {
		t.Fatal(err)
	}
	// Another user cannot use u1's session.
	if _, err := s.SubmitVerification(asUser("u2"), &kycv1.SubmitVerificationRequest{VerificationId: "sess-1"}); status.Code(err) != codes.NotFound {
		t.Fatalf("someone else's session: %v", err)
	}
}

func TestRecordKycReview(t *testing.T) {
	s, internal := newKycServers()
	if _, err := s.StartVerification(asUser("u1"), &kycv1.StartVerificationRequest{DocumentType: kycv1.DocumentType_DOCUMENT_TYPE_PASSPORT, Applicant: applicant}); err != nil {
		t.Fatal(err)
	}
	req := &compliancev1.RecordKycReviewRequest{UserId: "u1", ApplicantId: "app-u1", ReviewStatus: compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_REJECTED, EventKey: "e1", RejectLabels: []string{"FORGERY"}}
	res, err := internal.RecordKycReview(context.Background(), req)
	if err != nil || !res.GetChanged() || res.GetState() != kycv1.VerificationState_VERIFICATION_STATE_REJECTED {
		t.Fatalf("record: %v, %v", res, err)
	}
	res, err = internal.RecordKycReview(context.Background(), req)
	if err != nil || res.GetChanged() {
		t.Fatalf("duplicate: %v, %v", res, err)
	}
	if _, err := internal.RecordKycReview(context.Background(), &compliancev1.RecordKycReviewRequest{UserId: "u1", ApplicantId: "app-x", ReviewStatus: compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown applicant: %v", err)
	}
	if _, err := internal.RecordKycReview(context.Background(), &compliancev1.RecordKycReviewRequest{UserId: "u1", ApplicantId: "app-u1"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("no review: %v", err)
	}
	if _, err := (&Server{}).RecordKycReview(context.Background(), req); status.Code(err) != codes.Unimplemented {
		t.Fatalf("kyc not configured: %v", err)
	}
	// After a final rejection the user cannot start again.
	if _, err := s.StartVerification(asUser("u1"), &kycv1.StartVerificationRequest{DocumentType: kycv1.DocumentType_DOCUMENT_TYPE_PASSPORT, Applicant: applicant}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("restart after rejection: %v", err)
	}
}

func (m *store) SaveIdentity(context.Context, kyc.SealedIdentity) error { return nil }

func (m *store) FirstIdentity(context.Context, string) (kyc.SealedIdentity, error) {
	return kyc.SealedIdentity{}, kyc.ErrNotFound
}
