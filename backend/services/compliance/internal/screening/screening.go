// Package screening checks customers and beneficiaries against sanctions
// lists (and customers against politically exposed persons), decides
// what a match means, and keeps the review cases a possible match opens.
//
// The lists themselves sit behind the Screener port: OpenSanctions'
// self-hosted yente in production (internal/screening/yente), a small
// deterministic list of fictional people everywhere else
// (internal/screening/simulated). Nothing here talks to a database or
// the network directly.
//
// Decisions fail closed. A list that cannot be asked is never "clear";
// a HIT or POTENTIAL_MATCH opens a case rather than refusing silently,
// and the case holds every transfer from or to the party until a person
// resolves it as a false positive.
package screening

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// SubjectKind is who is screened.
type SubjectKind string

// Subject kinds.
const (
	// KindCustomer is a Borderless customer; the subject ID is their user ID.
	KindCustomer SubjectKind = "CUSTOMER"
	// KindBeneficiary is a saved recipient; the subject ID is the
	// recipients-service ID.
	KindBeneficiary SubjectKind = "BENEFICIARY"
)

// Trigger is why a screening ran.
type Trigger string

// Triggers.
const (
	TriggerOnboarding       Trigger = "ONBOARDING"
	TriggerBeneficiaryAdded Trigger = "BENEFICIARY_ADDED"
	// TriggerTransfer: a beneficiary with no screening on record (saved
	// before screening existed) screened when first paid.
	TriggerTransfer Trigger = "TRANSFER"
	TriggerDaily    Trigger = "DAILY"
)

// Outcome is what a screening concluded.
type Outcome string

// Outcomes.
const (
	OutcomeClear          Outcome = "CLEAR"
	OutcomePotentialMatch Outcome = "POTENTIAL_MATCH"
	OutcomeHit            Outcome = "HIT"
)

// Blocking reports whether the outcome holds the party for review.
func (o Outcome) Blocking() bool { return o == OutcomeHit || o == OutcomePotentialMatch }

// CaseStatus is where a review case stands.
type CaseStatus string

// Case statuses. A case is OPEN until it has a decision.
const (
	CaseOpen          CaseStatus = "OPEN"
	CaseFalsePositive CaseStatus = "FALSE_POSITIVE"
	CaseTrueMatch     CaseStatus = "TRUE_MATCH"
)

// Errors.
var (
	// ErrUnavailable: the lists could not be checked. Never treat it as clear.
	ErrUnavailable = errors.New("screening: sanctions lists unavailable")
	// ErrInvalid: the request is malformed.
	ErrInvalid = errors.New("screening: invalid request")
	// ErrAlreadyScreened: the subject already has today's daily screening.
	ErrAlreadyScreened = errors.New("screening: already screened today")
	// ErrCaseNotFound: no such case.
	ErrCaseNotFound = errors.New("screening: case not found")
	// ErrCaseDecided: the case already has its decision.
	ErrCaseDecided = errors.New("screening: case already decided")
	// ErrAuditUnavailable: a staff decision could not be audited, so it
	// was not made.
	ErrAuditUnavailable = errors.New("screening: audit log unavailable")
)

// Subject is a person to screen, as last known.
type Subject struct {
	Kind        SubjectKind
	ID          string
	OwnerUserID string // the customer themself, or the sender who saved the beneficiary
	FullName    string
	BirthDate   string // YYYY-MM-DD, optional
	Nationality string // ISO 3166-1 alpha-2, lower case, optional
}

// SubjectRef identifies a subject.
type SubjectRef struct {
	Kind SubjectKind
	ID   string
}

// Ref returns the subject's reference.
func (s Subject) Ref() SubjectRef { return SubjectRef{Kind: s.Kind, ID: s.ID} }

// Query is one Person to match.
type Query struct {
	Names       []string
	BirthDate   string
	Nationality string
}

// Match is one list entity a query matched.
type Match struct {
	EntityID string   `json:"entity_id"`
	Caption  string   `json:"caption"`
	Score    float64  `json:"score"`
	Datasets []string `json:"datasets,omitempty"`
	Topics   []string `json:"topics,omitempty"`
}

// ListVersion is the version of a dataset a provider matched against.
type ListVersion struct {
	Dataset   string
	Version   string
	UpdatedAt time.Time // when the list data was last updated
	Provider  string
}

// Result is the matches for one query, best first.
type Result struct {
	Matches []Match
	List    ListVersion
}

// Screener is the port to a sanctions/PEP matching engine.
type Screener interface {
	// Screen matches each query against the dataset and returns one
	// result per query, in order. Any failure wraps ErrUnavailable.
	Screen(ctx context.Context, dataset string, queries []Query) ([]Result, error)
	// ListVersion reports the dataset version the engine serves. A
	// failure wraps ErrUnavailable.
	ListVersion(ctx context.Context, dataset string) (ListVersion, error)
	// Provider names the engine ("yente", "simulated").
	Provider() string
}

// Thresholds turn a match score into an outcome.
type Thresholds struct {
	Hit    float64 // at or above: HIT
	Review float64 // at or above (and below Hit): POTENTIAL_MATCH
}

// DefaultThresholds suit yente's logic-v2 scores, where 0.7 is the
// engine's own default match threshold. Tune them against a sample of
// real customer names before go-live (see the README).
var DefaultThresholds = Thresholds{Hit: 0.90, Review: 0.70}

// Validate reports whether the thresholds make sense.
func (t Thresholds) Validate() error {
	if t.Review <= 0 || t.Hit > 1 || t.Review >= t.Hit {
		return fmt.Errorf("%w: thresholds need 0 < review (%v) < hit (%v) <= 1", ErrInvalid, t.Review, t.Hit)
	}
	return nil
}

// Decide is the outcome of the best match.
func (t Thresholds) Decide(matches []Match) Outcome {
	top := TopScore(matches)
	switch {
	case top >= t.Hit:
		return OutcomeHit
	case top >= t.Review:
		return OutcomePotentialMatch
	default:
		return OutcomeClear
	}
}

// TopScore is the best score, or 0.
func TopScore(matches []Match) float64 {
	var top float64
	for _, m := range matches {
		if m.Score > top {
			top = m.Score
		}
	}
	return top
}

// Flagged returns the matches at or above the review threshold.
func (t Thresholds) Flagged(matches []Match) []Match {
	var out []Match
	for _, m := range matches {
		if m.Score >= t.Review {
			out = append(out, m)
		}
	}
	return out
}

// NeedsCase reports whether flagged matches need a (new) review case,
// given the entities a reviewer already discounted for this subject (as
// false positives) and the highest score each had then. A match is
// discounted only if it scores no higher than when it was discounted: a
// better match (new list data, say) is reviewed again.
func NeedsCase(flagged []Match, discounted map[string]float64) bool {
	for _, m := range flagged {
		prev, ok := discounted[m.EntityID]
		if !ok || m.Score > prev {
			return true
		}
	}
	return false
}

// Names returns the name forms to screen: the name as given (whitespace
// collapsed) and, for a name in Ethiopic script, its Latin
// transliterations.
func Names(fullName string) []string {
	name := strings.Join(strings.Fields(fullName), " ")
	if name == "" {
		return nil
	}
	out := []string{name}
	for _, t := range Transliterate(name) {
		if !containsFold(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// Screening is one recorded screening decision.
type Screening struct {
	ID            string
	Subject       Subject
	Trigger       Trigger
	RunDate       time.Time // the UTC day, for TriggerDaily only
	Dataset       string
	List          ListVersion
	Names         []string // every name form screened
	Outcome       Outcome
	TopScore      float64
	Thresholds    Thresholds
	Matches       []Match // the top matches, best first
	AuditRecordID string  // UUIDv7, reused on every audit attempt
	ScreenedAt    time.Time

	// Set by the store.
	CaseID     string // the case this screening opened or joined
	CaseOpened bool
	// Suppressed: blocking by score, but every flagged match had already
	// been discounted for this subject, so no case and no hold.
	Suppressed bool
}

// Effective is the outcome that governs the party: a suppressed
// screening is clear.
func (s Screening) Effective() Outcome {
	if s.Suppressed {
		return OutcomeClear
	}
	return s.Outcome
}

// Case is a review case opened by a HIT or POTENTIAL_MATCH.
type Case struct {
	ID          string
	Kind        SubjectKind
	SubjectID   string
	OwnerUserID string
	Severity    Outcome
	OpenedAt    time.Time
	ScreeningID string
	Matches     []Match
	ListVersion string
	Status      CaseStatus
	DecidedBy   string
	DecidedAt   *time.Time
	Note        string
}

// Store is the persistence boundary (internal/postgres).
type Store interface {
	// SaveScreening records the subject's latest details and the
	// screening. For a blocking outcome it joins the subject's open case,
	// or opens one unless NeedsCase says every flagged match was already
	// discounted (then Suppressed). It returns the screening with
	// CaseID, CaseOpened and Suppressed set; ErrAlreadyScreened for a
	// second daily screening of a subject on one day.
	SaveScreening(ctx context.Context, s Screening) (Screening, error)
	// MarkAudited records that the screening's audit record is stored.
	MarkAudited(ctx context.Context, screeningID string, at time.Time) error
	// Unaudited returns screenings older than before whose audit record
	// is not yet confirmed, oldest first.
	Unaudited(ctx context.Context, before time.Time, limit int) ([]Screening, error)
	// HasScreening reports whether the subject was ever screened.
	HasScreening(ctx context.Context, ref SubjectRef) (bool, error)
	// BlockingCases returns the subjects' cases that are open or were
	// confirmed as true matches.
	BlockingCases(ctx context.Context, refs []SubjectRef) ([]Case, error)
	// ResolveCase records the case's one decision. audit runs inside the
	// transaction; if it fails nothing is decided. ErrCaseNotFound,
	// ErrCaseDecided.
	ResolveCase(ctx context.Context, caseID string, status CaseStatus, by, note string, at time.Time, audit func(context.Context, Case) error) (Case, error)
	// ListCases returns cases with the status, oldest first, after the
	// given case ID (paging).
	ListCases(ctx context.Context, status CaseStatus, afterID string, limit int) ([]Case, error)
	// RecordListVersion stores a list version the first time it is seen.
	RecordListVersion(ctx context.Context, v ListVersion, observedAt time.Time) error
	// CurrentListVersion is the most recently seen version of a dataset.
	CurrentListVersion(ctx context.Context, dataset string) (ListVersion, bool, error)
	// DueForRescreen returns subjects (latest details) with no daily
	// screening on day, up to limit.
	DueForRescreen(ctx context.Context, day time.Time, limit int) ([]Subject, error)
}

// CleanSubject validates and normalizes a subject.
func CleanSubject(s Subject) (Subject, error) {
	s.ID = strings.TrimSpace(s.ID)
	s.OwnerUserID = strings.TrimSpace(s.OwnerUserID)
	s.FullName = strings.Join(strings.Fields(s.FullName), " ")
	s.BirthDate = strings.TrimSpace(s.BirthDate)
	s.Nationality = strings.ToLower(strings.TrimSpace(s.Nationality))
	switch {
	case s.Kind != KindCustomer && s.Kind != KindBeneficiary:
		return Subject{}, fmt.Errorf("%w: unknown subject kind %q", ErrInvalid, s.Kind)
	case s.ID == "" || s.OwnerUserID == "":
		return Subject{}, fmt.Errorf("%w: subject and owner IDs are required", ErrInvalid)
	case s.FullName == "":
		return Subject{}, fmt.Errorf("%w: full name is required", ErrInvalid)
	case len([]rune(s.FullName)) > 200:
		return Subject{}, fmt.Errorf("%w: full name is longer than 200 characters", ErrInvalid)
	}
	for _, r := range s.FullName {
		if unicode.IsControl(r) {
			return Subject{}, fmt.Errorf("%w: full name has control characters", ErrInvalid)
		}
	}
	if s.BirthDate != "" {
		if _, err := time.Parse(time.DateOnly, s.BirthDate); err != nil {
			return Subject{}, fmt.Errorf("%w: birth date must be YYYY-MM-DD", ErrInvalid)
		}
	}
	if s.Nationality != "" && (len(s.Nationality) != 2 || !isLowerASCII(s.Nationality)) {
		return Subject{}, fmt.Errorf("%w: nationality must be an ISO 3166-1 alpha-2 code", ErrInvalid)
	}
	return s, nil
}

func isLowerASCII(s string) bool {
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// QueryFor builds the matching query for a subject.
func QueryFor(s Subject) Query {
	return Query{Names: Names(s.FullName), BirthDate: s.BirthDate, Nationality: s.Nationality}
}

// MaxStoredMatches is how many of the best matches a screening keeps.
const MaxStoredMatches = 5

// topMatches sorts best first and keeps MaxStoredMatches.
func topMatches(m []Match) []Match {
	out := append([]Match(nil), m...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > MaxStoredMatches {
		out = out[:MaxStoredMatches]
	}
	return out
}
