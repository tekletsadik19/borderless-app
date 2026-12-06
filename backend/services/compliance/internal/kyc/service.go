package kyc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/borderless/backend/libs/adapters"
)

// Errors the service returns; the server maps them onto status codes.
var (
	// ErrInvalid: the request itself is wrong.
	ErrInvalid = errors.New("kyc: invalid request")
	// ErrNotFound: no such verification session for this user.
	ErrNotFound = errors.New("kyc: not found")
	// ErrCannotStart: the user's state does not allow (re)starting
	// (REJECTED or MANUAL_REVIEW).
	ErrCannotStart = errors.New("kyc: verification cannot be started in the current state")
	// ErrNotPending: uploads and submission need a started verification.
	ErrNotPending = errors.New("kyc: no verification in progress")
	// ErrUnknownApplicant: a review for an applicant that is not this
	// user's.
	ErrUnknownApplicant = errors.New("kyc: unknown applicant")
	// ErrConflict: the store refused an append because another one won
	// the race for the same sequence number.
	ErrConflict = errors.New("kyc: concurrent transition")
	// ErrDuplicateEvent: the store already holds a transition for this
	// event key.
	ErrDuplicateEvent = errors.New("kyc: event already recorded")
	// ErrVendorUnavailable: the vendor (or partner-adapters) could not be
	// reached; try again later.
	ErrVendorUnavailable = errors.New("kyc: verification provider unavailable")
	// ErrVendorRefused: the vendor refused the step (e.g. submitting
	// before both photos were uploaded).
	ErrVendorRefused = errors.New("kyc: verification provider refused the request")
)

// MaxPhotoBytes bounds one uploaded photo.
const MaxPhotoBytes = 10 << 20

// Sources of a transition, kept with it for the audit trail.
const (
	SourceStart   = "start"          // the user started (or restarted)
	SourceSubmit  = "submit"         // the review read right after submitting
	SourceStatus  = "status_check"   // the review read when the user asked for status
	SourceWebhook = "vendor_webhook" // the vendor's webhook, via partner-adapters
)

// Applicant links a user to the vendor's applicant. One per user.
type Applicant struct {
	UserID      string
	ApplicantID string
	PartnerID   string
	Simulated   bool
	CreatedAt   time.Time
}

// Session is one attempt at verification: the document the user chose and
// its issuing country. The uploads and the submission name it.
type Session struct {
	ID           string
	UserID       string
	DocumentType adapters.DocumentType
	CountryCode  string
	CreatedAt    time.Time
}

// Transition is one row of a user's append-only state history. Seq counts
// from 1 per user, and From is always the previous row's To (the store
// enforces both).
type Transition struct {
	UserID       string
	Seq          int
	From         State
	To           State
	Source       string
	Review       adapters.ReviewStatus // empty for SourceStart
	RejectLabels []string
	EventKey     string // empty unless the transition came from an event
	Simulated    bool
	At           time.Time
}

// Status is where a user stands.
type Status struct {
	State     State
	CanStart  bool
	UpdatedAt time.Time // zero when NotStarted
	Simulated bool
}

// Store persists applicants, sessions and the transition history. Every
// table is append-only.
type Store interface {
	// Applicant returns the user's applicant, or ErrNotFound.
	Applicant(ctx context.Context, userID string) (Applicant, error)
	// CreateApplicant records an applicant; if the user already has one,
	// that one is returned (the first writer wins).
	CreateApplicant(ctx context.Context, a Applicant) (Applicant, error)
	CreateSession(ctx context.Context, s Session) error
	// Session returns a session, or ErrNotFound.
	Session(ctx context.Context, id string) (Session, error)
	// Latest returns the user's last transition, or ErrNotFound.
	Latest(ctx context.Context, userID string) (Transition, error)
	// SaveIdentity records the sealed identity a user declared for a
	// session. Append-only.
	SaveIdentity(ctx context.Context, id SealedIdentity) error
	// FirstIdentity returns the identity declared when the user's vendor
	// applicant was created, or ErrNotFound. That is the one the vendor
	// verifies: a restart does not change the applicant.
	FirstIdentity(ctx context.Context, userID string) (SealedIdentity, error)
	// Append adds a transition. ErrConflict when t.Seq is taken,
	// ErrDuplicateEvent when t.EventKey was already recorded for the user.
	Append(ctx context.Context, t Transition) error
}

// Details is what the user declares about themselves; passed to the
// vendor, and kept sealed per user (see Sealer) for the Transfer of Funds
// Regulation.
type Details struct {
	FirstName   string
	LastName    string
	BirthYear   int
	BirthMonth  int
	BirthDay    int
	CountryCode string // ISO 3166-1 alpha-2
}

// StartResult is what Start returns.
type StartResult struct {
	SessionID      string
	SDKToken       string
	TokenExpiresAt time.Time
	Status         Status
}

// Service runs the verification flow.
type Service struct {
	Store Store
	// Sealer protects the identity a user declares (name, date of birth,
	// country) so it can be erased by crypto-shredding. Without one the
	// identity is not kept, and a transfer needing it is refused.
	Sealer    Sealer
	Vendor    adapters.IdentityVerificationPort
	PartnerID string // the KYC vendor partner-adapters routes to, e.g. "sumsub"
	NewID     func() string
	Now       func() time.Time
	// RefreshAfter: a PENDING or MANUAL_REVIEW status older than this is
	// checked with the vendor when the user asks, in case a webhook was
	// lost. Zero means 30 seconds.
	RefreshAfter time.Duration
}

// MinimumAge is the youngest a sender may be.
const MinimumAge = 18

// maxAppendAttempts bounds retries when concurrent writers race for the
// same sequence number.
const maxAppendAttempts = 5

func (d Details) validate(now time.Time) error {
	for _, n := range []string{d.FirstName, d.LastName} {
		n = strings.TrimSpace(n)
		if n == "" || utf8.RuneCountInString(n) > 100 {
			return fmt.Errorf("%w: first and last name are required (at most 100 characters)", ErrInvalid)
		}
	}
	if !validCountry(d.CountryCode) {
		return fmt.Errorf("%w: country_code must be ISO 3166-1 alpha-2", ErrInvalid)
	}
	dob := time.Date(d.BirthYear, time.Month(d.BirthMonth), d.BirthDay, 0, 0, 0, 0, time.UTC)
	if dob.Year() != d.BirthYear || int(dob.Month()) != d.BirthMonth || dob.Day() != d.BirthDay {
		return fmt.Errorf("%w: birth date is not a calendar date", ErrInvalid)
	}
	if now.Before(dob.AddDate(MinimumAge, 0, 0)) || dob.Before(now.AddDate(-120, 0, 0)) {
		return fmt.Errorf("%w: senders must be at least %d", ErrInvalid, MinimumAge)
	}
	return nil
}

func validCountry(c string) bool {
	if len(c) != 2 {
		return false
	}
	for _, r := range c {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

func validDocument(t adapters.DocumentType) bool {
	return t == adapters.DocumentPassport || t == adapters.DocumentIDCard || t == adapters.DocumentResidencePermit
}

// current returns the user's last transition (zero Transition with To
// NotStarted when there is none).
func (s *Service) current(ctx context.Context, userID string) (Transition, error) {
	t, err := s.Store.Latest(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return Transition{UserID: userID, To: NotStarted}, nil
	}
	return t, err
}

func statusOf(t Transition) Status {
	return Status{State: t.To, CanStart: CanStart(t.To), UpdatedAt: t.At, Simulated: t.Simulated}
}

// Start begins or restarts verification: it makes sure the user has a
// vendor applicant, issues an SDK token, opens a session for the uploads,
// and moves the user to PENDING.
func (s *Service) Start(ctx context.Context, userID string, doc adapters.DocumentType, d Details) (StartResult, error) {
	if userID == "" || !validDocument(doc) {
		return StartResult{}, fmt.Errorf("%w: a passport, ID card or residence permit is required", ErrInvalid)
	}
	if err := d.validate(s.Now()); err != nil {
		return StartResult{}, err
	}
	cur, err := s.current(ctx, userID)
	if err != nil {
		return StartResult{}, err
	}
	if !startable(cur.To) {
		return StartResult{}, ErrCannotStart
	}

	app, err := s.Store.Applicant(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		created, cerr := s.Vendor.CreateApplicant(ctx, adapters.ApplicantRequest{
			UserID:      userID,
			FirstName:   strings.TrimSpace(d.FirstName),
			LastName:    strings.TrimSpace(d.LastName),
			DateOfBirth: fmt.Sprintf("%04d-%02d-%02d", d.BirthYear, d.BirthMonth, d.BirthDay),
			CountryCode: strings.ToUpper(d.CountryCode),
		})
		if cerr != nil {
			return StartResult{}, cerr
		}
		app, err = s.Store.CreateApplicant(ctx, Applicant{UserID: userID, ApplicantID: created.ApplicantID, PartnerID: s.PartnerID, Simulated: created.Simulated})
	}
	if err != nil {
		return StartResult{}, err
	}

	tok, err := s.Vendor.IssueSDKToken(ctx, userID)
	if err != nil {
		return StartResult{}, err
	}
	session := Session{ID: s.NewID(), UserID: userID, DocumentType: doc, CountryCode: strings.ToUpper(d.CountryCode)}
	if err := s.Store.CreateSession(ctx, session); err != nil {
		return StartResult{}, err
	}
	if err := s.saveIdentity(ctx, session.ID, userID, d); err != nil {
		return StartResult{}, err
	}

	st := statusOf(cur)
	if cur.To != Pending {
		t, err := s.appendTransition(ctx, userID, func(from State) (Transition, bool) {
			if !startable(from) {
				return Transition{}, false
			}
			return Transition{From: from, To: Pending, Source: SourceStart, Simulated: app.Simulated}, from != Pending
		})
		if err != nil {
			return StartResult{}, err
		}
		st = statusOf(t)
		if t.To != Pending { // someone else moved the state first
			return StartResult{}, ErrCannotStart
		}
	}
	return StartResult{SessionID: session.ID, SDKToken: tok.Token, TokenExpiresAt: tok.ExpiresAt, Status: st}, nil
}

// PhotoKind says what an uploaded photo shows.
type PhotoKind string

// PhotoKind values.
const (
	PhotoDocumentFront PhotoKind = "DOCUMENT_FRONT"
	PhotoSelfie        PhotoKind = "SELFIE"
)

var jpegMagic = []byte{0xff, 0xd8, 0xff}

// session loads one of the user's sessions and checks verification is in
// progress.
func (s *Service) session(ctx context.Context, userID, sessionID string) (Session, Applicant, error) {
	if userID == "" || sessionID == "" {
		return Session{}, Applicant{}, fmt.Errorf("%w: verification_id is required", ErrInvalid)
	}
	sess, err := s.Store.Session(ctx, sessionID)
	if errors.Is(err, ErrNotFound) || (err == nil && sess.UserID != userID) {
		return Session{}, Applicant{}, ErrNotFound
	}
	if err != nil {
		return Session{}, Applicant{}, err
	}
	cur, err := s.current(ctx, userID)
	if err != nil {
		return Session{}, Applicant{}, err
	}
	if cur.To != Pending {
		return Session{}, Applicant{}, ErrNotPending
	}
	app, err := s.Store.Applicant(ctx, userID)
	if err != nil {
		return Session{}, Applicant{}, err
	}
	return sess, app, nil
}

// Upload sends one photo for a session to the vendor.
func (s *Service) Upload(ctx context.Context, userID, sessionID string, photo PhotoKind, jpeg []byte) error {
	if photo != PhotoDocumentFront && photo != PhotoSelfie {
		return fmt.Errorf("%w: photo must be the document front or a selfie", ErrInvalid)
	}
	if len(jpeg) == 0 || len(jpeg) > MaxPhotoBytes || !bytes.HasPrefix(jpeg, jpegMagic) {
		return fmt.Errorf("%w: a JPEG of at most %d MiB is required", ErrInvalid, MaxPhotoBytes>>20)
	}
	sess, app, err := s.session(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	docType := sess.DocumentType
	if photo == PhotoSelfie {
		docType = adapters.DocumentSelfie
	}
	return s.Vendor.AddDocument(ctx, adapters.DocumentUpload{ApplicantID: app.ApplicantID, Type: docType, CountryCode: sess.CountryCode, Content: jpeg})
}

// Submit asks the vendor to review a session's photos and records the
// review if the vendor has already decided (the simulator decides at
// once; a real vendor usually answers later, by webhook).
func (s *Service) Submit(ctx context.Context, userID, sessionID string) (Status, error) {
	_, app, err := s.session(ctx, userID, sessionID)
	if err != nil {
		return Status{}, err
	}
	if err := s.Vendor.SubmitForReview(ctx, app.ApplicantID); err != nil {
		return Status{}, err
	}
	review, err := s.Vendor.GetReview(ctx, app.ApplicantID)
	if err != nil {
		// Submitted; the decision will arrive by webhook or the next
		// status check.
		return s.Status(ctx, userID)
	}
	st, _, err := s.apply(ctx, userID, review, SourceSubmit, "")
	return st, err
}

// Status returns where the user stands. A PENDING or MANUAL_REVIEW state
// that has not changed for RefreshAfter is checked with the vendor first,
// so a lost webhook cannot leave a user waiting forever; if the vendor is
// unreachable, the stored state is returned.
func (s *Service) Status(ctx context.Context, userID string) (Status, error) {
	if userID == "" {
		return Status{}, fmt.Errorf("%w: user is required", ErrInvalid)
	}
	cur, err := s.current(ctx, userID)
	if err != nil {
		return Status{}, err
	}
	refreshAfter := s.RefreshAfter
	if refreshAfter <= 0 {
		refreshAfter = 30 * time.Second
	}
	if (cur.To != Pending && cur.To != ManualReview) || s.Now().Sub(cur.At) < refreshAfter {
		return statusOf(cur), nil
	}
	app, err := s.Store.Applicant(ctx, userID)
	if err != nil {
		return statusOf(cur), nil // best effort: the stored state stands
	}
	review, err := s.Vendor.GetReview(ctx, app.ApplicantID)
	if err != nil {
		return statusOf(cur), nil // best effort: the stored state stands
	}
	st, _, err := s.apply(ctx, userID, review, SourceStatus, "")
	return st, err
}

// RecordReview applies a review the vendor reported for applicantID (by
// webhook). It is idempotent: a repeated eventKey, or a review that does
// not move the state, records nothing and reports changed=false.
func (s *Service) RecordReview(ctx context.Context, userID, applicantID string, review adapters.Review, eventKey string) (Status, bool, error) {
	if userID == "" || applicantID == "" {
		return Status{}, false, fmt.Errorf("%w: user_id and applicant_id are required", ErrInvalid)
	}
	app, err := s.Store.Applicant(ctx, userID)
	if errors.Is(err, ErrNotFound) || (err == nil && app.ApplicantID != applicantID) {
		return Status{}, false, ErrUnknownApplicant
	}
	if err != nil {
		return Status{}, false, err
	}
	return s.apply(ctx, userID, review, SourceWebhook, eventKey)
}

// apply moves the user's state according to a vendor review.
func (s *Service) apply(ctx context.Context, userID string, review adapters.Review, source, eventKey string) (Status, bool, error) {
	changed := false
	t, err := s.appendTransition(ctx, userID, func(from State) (Transition, bool) {
		to, ok := Next(from, review.Status)
		changed = ok
		return Transition{
			From: from, To: to, Source: source, Review: review.Status, RejectLabels: review.RejectLabels,
			EventKey: eventKey, Simulated: review.Simulated,
		}, ok
	})
	if errors.Is(err, ErrDuplicateEvent) {
		cur, cerr := s.current(ctx, userID)
		return statusOf(cur), false, cerr
	}
	if err != nil {
		return Status{}, false, err
	}
	return statusOf(t), changed, nil
}

// appendTransition appends the transition decide returns for the user's
// current state (or nothing, when decide says no), retrying when a
// concurrent writer took the sequence number first. It returns the user's
// latest transition afterwards.
func (s *Service) appendTransition(ctx context.Context, userID string, decide func(from State) (Transition, bool)) (Transition, error) {
	for range maxAppendAttempts {
		cur, err := s.current(ctx, userID)
		if err != nil {
			return Transition{}, err
		}
		t, ok := decide(cur.To)
		if !ok {
			return cur, nil
		}
		t.UserID, t.Seq, t.From, t.At = userID, cur.Seq+1, cur.To, s.Now()
		switch err := s.Store.Append(ctx, t); {
		case err == nil:
			return t, nil
		case errors.Is(err, ErrConflict):
			continue
		default:
			return Transition{}, err
		}
	}
	return Transition{}, fmt.Errorf("%w: gave up after %d attempts", ErrConflict, maxAppendAttempts)
}
