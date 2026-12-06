package kyc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
)

// memStore is an in-memory Store with the same guarantees as Postgres:
// sequence numbers are unique per user and an event key is recorded once.
type memStore struct {
	mu         sync.Mutex
	applicants map[string]Applicant
	sessions   map[string]Session
	history    map[string][]Transition
	conflictsN int // fail the next N appends with ErrConflict
	identities []SealedIdentity
}

func newMemStore() *memStore {
	return &memStore{applicants: map[string]Applicant{}, sessions: map[string]Session{}, history: map[string][]Transition{}}
}

func (m *memStore) Applicant(_ context.Context, userID string) (Applicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.applicants[userID]
	if !ok {
		return Applicant{}, ErrNotFound
	}
	return a, nil
}

func (m *memStore) CreateApplicant(_ context.Context, a Applicant) (Applicant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.applicants[a.UserID]; ok {
		return existing, nil
	}
	m.applicants[a.UserID] = a
	return a, nil
}

func (m *memStore) CreateSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	return nil
}

func (m *memStore) Session(_ context.Context, id string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return s, nil
}

func (m *memStore) Latest(_ context.Context, userID string) (Transition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.history[userID]
	if len(h) == 0 {
		return Transition{}, ErrNotFound
	}
	return h[len(h)-1], nil
}

func (m *memStore) Append(_ context.Context, t Transition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conflictsN > 0 {
		m.conflictsN--
		return ErrConflict
	}
	h := m.history[t.UserID]
	if t.Seq != len(h)+1 {
		return ErrConflict
	}
	if (len(h) == 0 && t.From != NotStarted) || (len(h) > 0 && h[len(h)-1].To != t.From) {
		return fmt.Errorf("broken chain: %s after %v", t.From, h)
	}
	for _, prev := range h {
		if t.EventKey != "" && prev.EventKey == t.EventKey {
			return ErrDuplicateEvent
		}
	}
	m.history[t.UserID] = append(h, t)
	return nil
}

// fakeVendor is an IdentityVerificationPort with a settable review.
type fakeVendor struct {
	mu        sync.Mutex
	created   []adapters.ApplicantRequest
	docs      []adapters.DocumentUpload
	submitted int
	review    adapters.Review
	reviewErr error
	err       error // returned by every call when set
	reviews   int
}

func (f *fakeVendor) CreateApplicant(_ context.Context, r adapters.ApplicantRequest) (adapters.Applicant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return adapters.Applicant{}, f.err
	}
	f.created = append(f.created, r)
	return adapters.Applicant{ApplicantID: "app-" + r.UserID, Simulated: true}, nil
}

func (f *fakeVendor) IssueSDKToken(_ context.Context, userID string) (adapters.SDKToken, error) {
	if f.err != nil {
		return adapters.SDKToken{}, f.err
	}
	return adapters.SDKToken{Token: "tok-" + userID, ExpiresAt: time.Unix(2_000_000_000, 0)}, nil
}

func (f *fakeVendor) AddDocument(_ context.Context, d adapters.DocumentUpload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.docs = append(f.docs, d)
	return nil
}

func (f *fakeVendor) SubmitForReview(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.submitted++
	return nil
}

func (f *fakeVendor) GetReview(context.Context, string) (adapters.Review, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reviews++
	if f.reviewErr != nil {
		return adapters.Review{}, f.reviewErr
	}
	return f.review, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)} }
func (c *clock) idGen() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("s%d", n) }
}
func details(last string) Details {
	return Details{FirstName: "Selam", LastName: last, BirthYear: 1990, BirthMonth: 4, BirthDay: 2, CountryCode: "nl"}
}
func (c *clock) service(st *memStore, v *fakeVendor) *Service {
	return &Service{Store: st, Vendor: v, PartnerID: "sumsub", NewID: c.idGen(), Now: c.now}
}

var jpeg = []byte{0xff, 0xd8, 0xff, 0xe0, 1}

func TestService_FullFlowGreen(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{review: adapters.Review{Status: adapters.ReviewApproved, Simulated: true}}
	svc := c.service(st, v)

	before, _ := svc.Status(ctx, "u1")
	if before.State != NotStarted || !before.CanStart || !before.UpdatedAt.IsZero() {
		t.Fatalf("before: %+v", before)
	}

	res, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))
	if err != nil {
		t.Fatal(err)
	}
	if res.SessionID != "s1" || res.SDKToken != "tok-u1" || res.Status.State != Pending || res.Status.CanStart {
		t.Fatalf("start: %+v", res)
	}
	if len(v.created) != 1 || v.created[0].DateOfBirth != "1990-04-02" || v.created[0].CountryCode != "NL" {
		t.Fatalf("vendor applicant: %+v", v.created)
	}

	if err := svc.Upload(ctx, "u1", res.SessionID, PhotoDocumentFront, jpeg); err != nil {
		t.Fatal(err)
	}
	if err := svc.Upload(ctx, "u1", res.SessionID, PhotoSelfie, jpeg); err != nil {
		t.Fatal(err)
	}
	if len(v.docs) != 2 || v.docs[0].Type != adapters.DocumentPassport || v.docs[1].Type != adapters.DocumentSelfie || v.docs[0].CountryCode != "NL" || v.docs[0].ApplicantID != "app-u1" {
		t.Fatalf("documents: %+v", v.docs)
	}

	c.advance(time.Second)
	got, err := svc.Submit(ctx, "u1", res.SessionID)
	if err != nil || got.State != Verified || !got.Simulated || !got.CanStart {
		t.Fatalf("submit: %+v, %v", got, err)
	}
	h := st.history["u1"]
	if len(h) != 2 || h[0].Source != SourceStart || h[1].Source != SourceSubmit || h[1].Review != adapters.ReviewApproved {
		t.Fatalf("history: %+v", h)
	}
}

func TestService_SubmitPendingThenWebhookDecides(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{review: adapters.Review{Status: adapters.ReviewPending}}
	svc := c.service(st, v)
	res, _ := svc.Start(ctx, "u1", adapters.DocumentIDCard, details("Tesfaye"))
	got, err := svc.Submit(ctx, "u1", res.SessionID)
	if err != nil || got.State != Pending {
		t.Fatalf("submit: %+v, %v", got, err)
	}

	retry := adapters.Review{Status: adapters.ReviewRetry, RejectLabels: []string{"UNSATISFACTORY_PHOTOS"}}
	got, changed, err := svc.RecordReview(ctx, "u1", "app-u1", retry, "evt-1")
	if err != nil || !changed || got.State != RetryRequired || !got.CanStart {
		t.Fatalf("webhook: %+v, %v, %v", got, changed, err)
	}
	// Sumsub sends the final webhook again.
	got, changed, err = svc.RecordReview(ctx, "u1", "app-u1", retry, "evt-1")
	if err != nil || changed || got.State != RetryRequired {
		t.Fatalf("duplicate event: %+v, %v, %v", got, changed, err)
	}
	// A second, different event with the same review is a no-op too.
	if _, changed, _ = svc.RecordReview(ctx, "u1", "app-u1", retry, "evt-2"); changed {
		t.Fatal("same review twice changed the state")
	}
	if n := len(st.history["u1"]); n != 2 {
		t.Fatalf("history has %d rows, want 2", n)
	}
	last := st.history["u1"][1]
	if last.Source != SourceWebhook || last.EventKey != "evt-1" || len(last.RejectLabels) != 1 {
		t.Fatalf("recorded transition: %+v", last)
	}

	// The user tries again: same applicant, new session, back to PENDING.
	res2, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))
	if err != nil || res2.SessionID == res.SessionID || res2.Status.State != Pending || len(v.created) != 1 {
		t.Fatalf("restart: %+v, %v (vendor applicants %d)", res2, err, len(v.created))
	}
	if _, changed, _ := svc.RecordReview(ctx, "u1", "app-u1", adapters.Review{Status: adapters.ReviewApproved}, "evt-3"); !changed {
		t.Fatal("GREEN after resubmission did not verify")
	}
	if st, _ := svc.Status(ctx, "u1"); st.State != Verified {
		t.Fatalf("status: %+v", st)
	}
}

func TestService_RejectedIsFinal(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{review: adapters.Review{Status: adapters.ReviewRejected}}
	svc := c.service(st, v)
	res, _ := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Reject"))
	if got, _ := svc.Submit(ctx, "u1", res.SessionID); got.State != Rejected || got.CanStart {
		t.Fatalf("submit: %+v", got)
	}
	if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Reject")); !errors.Is(err, ErrCannotStart) {
		t.Fatalf("restart after REJECTED: %v", err)
	}
	if _, changed, _ := svc.RecordReview(ctx, "u1", "app-u1", adapters.Review{Status: adapters.ReviewApproved}, "late"); changed {
		t.Fatal("a review moved the user out of REJECTED")
	}
	if err := svc.Upload(ctx, "u1", res.SessionID, PhotoSelfie, jpeg); !errors.Is(err, ErrNotPending) {
		t.Fatalf("upload after decision: %v", err)
	}
}

func TestService_ManualReviewBlocksRestart(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{review: adapters.Review{Status: adapters.ReviewOnHold}}
	svc := c.service(st, v)
	res, _ := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Review"))
	if got, _ := svc.Submit(ctx, "u1", res.SessionID); got.State != ManualReview {
		t.Fatalf("submit: %+v", got)
	}
	if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Review")); !errors.Is(err, ErrCannotStart) {
		t.Fatalf("restart in MANUAL_REVIEW: %v", err)
	}
}

func TestService_StatusRefreshesStaleStatesFromTheVendor(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{review: adapters.Review{Status: adapters.ReviewInit}}
	svc := c.service(st, v)
	svc.RefreshAfter = time.Minute
	_, _ = svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))

	v.review = adapters.Review{Status: adapters.ReviewApproved}
	if got, _ := svc.Status(ctx, "u1"); got.State != Pending || v.reviews != 0 {
		t.Fatalf("fresh PENDING must not call the vendor: %+v, %d calls", got, v.reviews)
	}
	c.advance(2 * time.Minute)
	v.reviewErr = errors.New("down")
	if got, err := svc.Status(ctx, "u1"); err != nil || got.State != Pending {
		t.Fatalf("vendor down: %+v, %v", got, err)
	}
	v.reviewErr = nil
	got, err := svc.Status(ctx, "u1")
	if err != nil || got.State != Verified || st.history["u1"][1].Source != SourceStatus {
		t.Fatalf("stale PENDING after a lost webhook: %+v, %v", got, err)
	}
	calls := v.reviews
	c.advance(time.Hour)
	_, _ = svc.Status(ctx, "u1")
	if v.reviews != calls {
		t.Fatal("VERIFIED must not be re-checked on every status read")
	}
}

func TestService_RecordReviewRejectsUnknownApplicants(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{}
	svc := c.service(st, v)
	if _, _, err := svc.RecordReview(ctx, "u1", "app-u1", adapters.Review{Status: adapters.ReviewApproved}, "e"); !errors.Is(err, ErrUnknownApplicant) {
		t.Fatalf("no applicant: %v", err)
	}
	_, _ = svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))
	if _, _, err := svc.RecordReview(ctx, "u1", "app-u2", adapters.Review{Status: adapters.ReviewApproved}, "e"); !errors.Is(err, ErrUnknownApplicant) {
		t.Fatalf("another user's applicant: %v", err)
	}
}

func TestService_SessionsBelongToTheirUser(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{}
	svc := c.service(st, v)
	res, _ := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))
	_, _ = svc.Start(ctx, "u2", adapters.DocumentPassport, details("Tesfaye"))
	if err := svc.Upload(ctx, "u2", res.SessionID, PhotoSelfie, jpeg); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upload to someone else's session: %v", err)
	}
	if _, err := svc.Submit(ctx, "u2", res.SessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("submit someone else's session: %v", err)
	}
	if err := svc.Upload(ctx, "u1", "nope", PhotoSelfie, jpeg); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown session: %v", err)
	}
}

func TestService_Validation(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{}
	svc := c.service(st, v)
	young := details("Tesfaye")
	young.BirthYear = 2010
	badDate := details("Tesfaye")
	badDate.BirthMonth, badDate.BirthDay = 2, 30
	noName := details(" ")
	badCountry := details("Tesfaye")
	badCountry.CountryCode = "NLD"
	for name, d := range map[string]Details{"under 18": young, "30 February": badDate, "no last name": noName, "alpha-3 country": badCountry} {
		if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, d); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Start(ctx, "u1", adapters.DocumentSelfie, details("Tesfaye")); !errors.Is(err, ErrInvalid) {
		t.Errorf("selfie as the document: %v", err)
	}
	if len(v.created) != 0 {
		t.Fatal("invalid requests reached the vendor")
	}

	res, _ := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye"))
	for name, body := range map[string][]byte{"empty": nil, "png": {0x89, 'P', 'N', 'G'}, "too big": append(append([]byte{}, jpeg...), make([]byte, MaxPhotoBytes)...)} {
		if err := svc.Upload(ctx, "u1", res.SessionID, PhotoSelfie, body); !errors.Is(err, ErrInvalid) {
			t.Errorf("upload %s: %v", name, err)
		}
	}
	if err := svc.Upload(ctx, "u1", res.SessionID, PhotoKind("BACK"), jpeg); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown photo kind: %v", err)
	}
}

func TestService_RetriesConcurrentAppends(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{}
	svc := c.service(st, v)
	st.conflictsN = 2
	if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye")); err != nil {
		t.Fatalf("start with two lost races: %v", err)
	}
	st.conflictsN = maxAppendAttempts
	if _, _, err := svc.RecordReview(ctx, "u1", "app-u1", adapters.Review{Status: adapters.ReviewApproved}, "e"); !errors.Is(err, ErrConflict) {
		t.Fatalf("endless races: %v", err)
	}
}

func TestService_VendorErrorsPropagate(t *testing.T) {
	ctx := context.Background()
	c, st, v := newClock(), newMemStore(), &fakeVendor{err: ErrVendorUnavailable}
	svc := c.service(st, v)
	if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Tesfaye")); !errors.Is(err, ErrVendorUnavailable) {
		t.Fatalf("start: %v", err)
	}
	if got, _ := svc.Status(ctx, "u1"); got.State != NotStarted {
		t.Fatalf("a failed start changed the state: %+v", got)
	}
}

func (m *memStore) SaveIdentity(_ context.Context, id SealedIdentity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.identities = append(m.identities, id)
	return nil
}

func (m *memStore) FirstIdentity(_ context.Context, userID string) (SealedIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.identities {
		if id.UserID == userID {
			return id, nil
		}
	}
	return SealedIdentity{}, ErrNotFound
}
