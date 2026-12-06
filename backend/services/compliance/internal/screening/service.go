package screening

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	"github.com/borderless/backend/services/compliance/internal/compliance"
)

// StaleMessage is logged at error level whenever a list is older than
// MaxListAge; alerting matches on it.
const StaleMessage = "sanctions lists stale"

// HitMessage is logged at error level for every screening that opens a
// case; alerting matches on it.
const HitMessage = "sanctions screening case opened"

// DefaultMaxListAge is how old the list data may be before new payouts
// are held. OpenSanctions publishes several times a day; 36h tolerates a
// missed day without letting a week-old list through.
const DefaultMaxListAge = 36 * time.Hour

// CaseReviewWindow is the ETA shown for a transfer held by a case.
const CaseReviewWindow = 24 * time.Hour

// Plain-language reasons shown to a sender. None of them says why in
// sanctions terms: telling a person they matched a list is tipping off.
const (
	reasonCase  = "We need to check a few details before this transfer can go through. We'll be in touch if we need anything from you."
	reasonStale = "Our safety checks are running late, so this transfer is waiting for a quick review."
)

// Auditor appends audit records (clients.Audit in production).
type Auditor interface {
	Record(ctx context.Context, e *auditv1.Entry) error
}

// Datasets are the lists each kind of subject is matched against.
type Datasets struct {
	// Customer: sanctions and PEPs ("default" in yente).
	Customer string
	// Beneficiary: sanctions only ("sanctions"); also the payout list
	// whose freshness gates transfers.
	Beneficiary string
}

// DefaultDatasets are yente's collection names.
var DefaultDatasets = Datasets{Customer: "default", Beneficiary: "sanctions"}

// For returns the dataset for a subject kind.
func (d Datasets) For(k SubjectKind) string {
	if k == KindCustomer {
		return d.Customer
	}
	return d.Beneficiary
}

// Service runs screenings and the checks built on them.
type Service struct {
	Screener   Screener
	Store      Store
	Audit      Auditor
	Thresholds Thresholds
	Datasets   Datasets
	MaxListAge time.Duration
	Logger     *slog.Logger
	Now        func() time.Time
	NewID      func() string // screening and case IDs
	NewAuditID func() string // UUIDv7 audit record IDs
}

var _ compliance.PartyGate = (*Service)(nil)

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) maxListAge() time.Duration {
	if s.MaxListAge > 0 {
		return s.MaxListAge
	}
	return DefaultMaxListAge
}

// ScreenCustomer screens a customer at onboarding (sanctions and PEPs).
func (s *Service) ScreenCustomer(ctx context.Context, subj Subject) (Screening, error) {
	subj.Kind = KindCustomer
	subj.OwnerUserID = subj.ID
	return s.screenOne(ctx, subj, TriggerOnboarding)
}

// ScreenBeneficiary screens a recipient as it is saved (sanctions).
func (s *Service) ScreenBeneficiary(ctx context.Context, subj Subject) (Screening, error) {
	subj.Kind = KindBeneficiary
	return s.screenOne(ctx, subj, TriggerBeneficiaryAdded)
}

func (s *Service) screenOne(ctx context.Context, subj Subject, trigger Trigger) (Screening, error) {
	subj, err := CleanSubject(subj)
	if err != nil {
		return Screening{}, err
	}
	out, err := s.screen(ctx, []Subject{subj}, trigger, time.Time{})
	if err != nil {
		return Screening{}, err
	}
	return out[0], nil
}

// screen matches subjects of one kind in a single provider call, then
// records, audits and reports each decision. A provider failure is
// ErrUnavailable and records nothing.
func (s *Service) screen(ctx context.Context, subjects []Subject, trigger Trigger, runDate time.Time) ([]Screening, error) {
	if len(subjects) == 0 {
		return nil, nil
	}
	dataset := s.Datasets.For(subjects[0].Kind)
	queries := make([]Query, len(subjects))
	for i, subj := range subjects {
		if subj.Kind != subjects[0].Kind {
			return nil, fmt.Errorf("%w: one kind per batch", ErrInvalid)
		}
		queries[i] = QueryFor(subj)
	}
	results, err := s.Screener.Screen(ctx, dataset, queries)
	if err != nil {
		return nil, unavailable(err)
	}
	if len(results) != len(subjects) {
		return nil, fmt.Errorf("%w: %d results for %d queries", ErrUnavailable, len(results), len(subjects))
	}

	out := make([]Screening, 0, len(subjects))
	for i, subj := range subjects {
		res := results[i]
		if res.List.Dataset == "" {
			res.List.Dataset = dataset
		}
		if res.List.Provider == "" {
			res.List.Provider = s.Screener.Provider()
		}
		matches := topMatches(res.Matches)
		sc := Screening{
			ID:            s.NewID(),
			Subject:       subj,
			Trigger:       trigger,
			RunDate:       runDate,
			Dataset:       dataset,
			List:          res.List,
			Names:         queries[i].Names,
			Outcome:       s.Thresholds.Decide(matches),
			TopScore:      TopScore(matches),
			Thresholds:    s.Thresholds,
			Matches:       matches,
			AuditRecordID: s.NewAuditID(),
			ScreenedAt:    s.now(),
		}
		saved, err := s.Store.SaveScreening(ctx, sc)
		if errors.Is(err, ErrAlreadyScreened) {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("screening: save: %w", err)
		}
		s.report(saved)
		s.audit(ctx, saved)
		out = append(out, saved)
	}
	return out, nil
}

func unavailable(err error) error {
	if errors.Is(err, ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

func (s *Service) report(sc Screening) {
	attrs := []any{
		"screening_id", sc.ID, "subject_kind", string(sc.Subject.Kind), "subject_id", sc.Subject.ID,
		"trigger", string(sc.Trigger), "outcome", string(sc.Outcome), "top_score", sc.TopScore,
		"dataset", sc.Dataset, "list_version", sc.List.Version, "case_id", sc.CaseID, "suppressed", sc.Suppressed,
	}
	switch {
	case sc.CaseOpened:
		s.Logger.Error(HitMessage, attrs...)
	case sc.Outcome.Blocking():
		s.Logger.Warn("sanctions screening matched", attrs...)
	default:
		s.Logger.Info("sanctions screening", attrs...)
	}
}

// audit appends the screening's audit record and marks it audited. A
// failure leaves it for FlushAudits: the decision itself is already
// stored and in force, so a blocking outcome blocks whether or not the
// audit log is reachable (fail closed), and every decision is audited
// eventually under the same record ID.
func (s *Service) audit(ctx context.Context, sc Screening) {
	if err := s.Audit.Record(ctx, screeningEntry(sc)); err != nil {
		log := s.Logger.Warn
		if sc.Outcome.Blocking() {
			log = s.Logger.Error
		}
		log("screening audit record not written yet; will retry", "screening_id", sc.ID, "error", err)
		return
	}
	if err := s.Store.MarkAudited(ctx, sc.ID, s.now()); err != nil {
		s.Logger.Warn("screening audit not marked; will re-append (idempotent)", "screening_id", sc.ID, "error", err)
	}
}

// FlushAudits re-appends audit records that were not confirmed, oldest
// first. The audit service is idempotent on the record ID.
func (s *Service) FlushAudits(ctx context.Context) (int, error) {
	pending, err := s.Store.Unaudited(ctx, s.now().Add(-time.Minute), 200)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, sc := range pending {
		if err := s.Audit.Record(ctx, screeningEntry(sc)); err != nil {
			return n, fmt.Errorf("screening: audit %s: %w", sc.ID, err)
		}
		if err := s.Store.MarkAudited(ctx, sc.ID, s.now()); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// AuditActor is the actor ID of every screening audit record.
const AuditActor = "compliance-screening"

func screeningEntry(sc Screening) *auditv1.Entry {
	outcome := auditv1.Outcome_OUTCOME_SUCCEEDED
	if sc.Effective().Blocking() {
		outcome = auditv1.Outcome_OUTCOME_DENIED
	}
	details := map[string]string{
		"screening_id":     sc.ID,
		"trigger":          string(sc.Trigger),
		"outcome":          string(sc.Outcome),
		"dataset":          sc.Dataset,
		"list_version":     sc.List.Version,
		"list_updated_at":  sc.List.UpdatedAt.UTC().Format(time.RFC3339),
		"provider":         sc.List.Provider,
		"top_score":        strconv.FormatFloat(sc.TopScore, 'f', 3, 64),
		"hit_threshold":    strconv.FormatFloat(sc.Thresholds.Hit, 'f', 3, 64),
		"review_threshold": strconv.FormatFloat(sc.Thresholds.Review, 'f', 3, 64),
		"match_count":      strconv.Itoa(len(sc.Matches)),
		"owner_user_id":    sc.Subject.OwnerUserID,
	}
	for i, m := range sc.Matches {
		if i >= 3 {
			break
		}
		details["match_"+strconv.Itoa(i+1)+"_entity"] = m.EntityID
		details["match_"+strconv.Itoa(i+1)+"_score"] = strconv.FormatFloat(m.Score, 'f', 3, 64)
	}
	if sc.CaseID != "" {
		details["case_id"] = sc.CaseID
	}
	if sc.Suppressed {
		details["suppressed"] = "true"
	}
	return &auditv1.Entry{
		RecordId:             sc.AuditRecordID,
		OccurredAtUnixMicros: sc.ScreenedAt.UnixMicro(),
		ActorType:            auditv1.ActorType_ACTOR_TYPE_SYSTEM,
		ActorId:              AuditActor,
		Action:               "compliance.screening." + actionVerb(sc.Outcome),
		TargetType:           targetType(sc.Subject.Kind),
		TargetId:             sc.Subject.ID,
		Simulated:            sc.List.Provider == "simulated",
		Outcome:              outcome,
		Details:              details,
	}
}

func actionVerb(o Outcome) string {
	switch o {
	case OutcomeHit:
		return "hit"
	case OutcomePotentialMatch:
		return "potential_match"
	default:
		return "clear"
	}
}

func targetType(k SubjectKind) string {
	if k == KindCustomer {
		return "customer"
	}
	return "beneficiary"
}

// CaseResolvedAction is the audit action of a reviewer's decision.
const CaseResolvedAction = "compliance.screening_case.resolved"

// ResolveCase records a reviewer's decision on a case. Fail closed: the
// decision commits only once its audit record is stored.
func (s *Service) ResolveCase(ctx context.Context, caseID string, status CaseStatus, by, note string) (Case, error) {
	if caseID == "" || by == "" || note == "" {
		return Case{}, fmt.Errorf("%w: case_id, decided_by and note are required", ErrInvalid)
	}
	if status != CaseFalsePositive && status != CaseTrueMatch {
		return Case{}, fmt.Errorf("%w: decision must be FALSE_POSITIVE or TRUE_MATCH", ErrInvalid)
	}
	recordID := s.NewAuditID()
	c, err := s.Store.ResolveCase(ctx, caseID, status, by, note, s.now(), func(ctx context.Context, c Case) error {
		if err := s.Audit.Record(ctx, &auditv1.Entry{
			RecordId:             recordID,
			OccurredAtUnixMicros: c.DecidedAt.UnixMicro(),
			ActorType:            auditv1.ActorType_ACTOR_TYPE_STAFF,
			ActorId:              by,
			Action:               CaseResolvedAction,
			TargetType:           "screening_case",
			TargetId:             c.ID,
			Reason:               note,
			Outcome:              auditv1.Outcome_OUTCOME_SUCCEEDED,
			Details: map[string]string{
				"decision":     string(status),
				"severity":     string(c.Severity),
				"subject_kind": string(c.Kind),
				"subject_id":   c.SubjectID,
				"screening_id": c.ScreeningID,
			},
		}); err != nil {
			return fmt.Errorf("%w: %v", ErrAuditUnavailable, err)
		}
		return nil
	})
	if err != nil {
		return Case{}, err
	}
	s.Logger.Info("screening case resolved", "case_id", c.ID, "decision", string(status), "decided_by", by)
	return c, nil
}

// ListCases returns cases with the status (OPEN by default).
func (s *Service) ListCases(ctx context.Context, status CaseStatus, afterID string, limit int) ([]Case, error) {
	if status == "" {
		status = CaseOpen
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListCases(ctx, status, afterID, limit)
}

// CheckParties implements compliance.PartyGate for the transfer check.
// In order, a transfer is held when:
//  1. the sender or beneficiary has an open (or confirmed) case;
//  2. it pays a beneficiary and the payout sanctions list is stale or
//     its version unknown;
//  3. the beneficiary was never screened (saved before screening
//     existed) and screening it now does not come back clear — including
//     when the lists cannot be reached.
func (s *Service) CheckParties(ctx context.Context, transferID, senderID string, b compliance.Beneficiary) (compliance.PartyCheck, error) {
	refs := []SubjectRef{{Kind: KindCustomer, ID: senderID}}
	if b.RecipientID != "" {
		refs = append(refs, SubjectRef{Kind: KindBeneficiary, ID: b.RecipientID})
	}
	cases, err := s.Store.BlockingCases(ctx, refs)
	if err != nil {
		return compliance.PartyCheck{}, err
	}
	if len(cases) > 0 {
		ids := make([]string, len(cases))
		for i, c := range cases {
			ids[i] = c.ID
		}
		s.Logger.Warn("transfer held: party under screening review", "transfer_id", transferID, "case_ids", ids)
		return compliance.PartyCheck{Hold: true, Reason: reasonCase, CaseIDs: ids, ReviewWindow: CaseReviewWindow}, nil
	}
	if b.RecipientID == "" {
		return compliance.PartyCheck{}, nil
	}

	if fresh, err := s.listFresh(ctx, s.Datasets.Beneficiary); err != nil {
		return compliance.PartyCheck{}, err
	} else if !fresh {
		s.Logger.Warn("transfer held: sanctions lists stale", "transfer_id", transferID)
		return compliance.PartyCheck{Hold: true, Reason: reasonStale}, nil
	}

	screened, err := s.Store.HasScreening(ctx, SubjectRef{Kind: KindBeneficiary, ID: b.RecipientID})
	if err != nil {
		return compliance.PartyCheck{}, err
	}
	if screened {
		return compliance.PartyCheck{}, nil
	}
	sc, err := s.screenOne(ctx, Subject{
		Kind: KindBeneficiary, ID: b.RecipientID, OwnerUserID: senderID, FullName: b.Name,
	}, TriggerTransfer)
	switch {
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrInvalid):
		s.Logger.Warn("transfer held: beneficiary could not be screened", "transfer_id", transferID, "recipient_id", b.RecipientID, "error", err)
		return compliance.PartyCheck{Hold: true, Reason: reasonStale}, nil
	case err != nil:
		return compliance.PartyCheck{}, err
	}
	if sc.Effective().Blocking() {
		return compliance.PartyCheck{Hold: true, Reason: reasonCase, CaseIDs: []string{sc.CaseID}, ReviewWindow: CaseReviewWindow}, nil
	}
	return compliance.PartyCheck{}, nil
}

// ListState is a dataset's current version and whether it is stale.
type ListState struct {
	ListVersion
	Known bool
	Stale bool
}

// listFresh reports whether the dataset's current version is known and
// younger than MaxListAge; stale (or unknown) is logged at error level.
func (s *Service) listFresh(ctx context.Context, dataset string) (bool, error) {
	st, err := s.listState(ctx, dataset)
	if err != nil {
		return false, err
	}
	if st.Stale {
		s.logStale(st)
	}
	return !st.Stale, nil
}

func (s *Service) listState(ctx context.Context, dataset string) (ListState, error) {
	v, ok, err := s.Store.CurrentListVersion(ctx, dataset)
	if err != nil {
		return ListState{}, err
	}
	if !ok {
		return ListState{ListVersion: ListVersion{Dataset: dataset}, Stale: true}, nil
	}
	return ListState{ListVersion: v, Known: true, Stale: s.now().Sub(v.UpdatedAt) > s.maxListAge()}, nil
}

func (s *Service) logStale(st ListState) {
	age := ""
	if st.Known {
		age = s.now().Sub(st.UpdatedAt).Round(time.Minute).String()
	}
	s.Logger.Error(StaleMessage, "dataset", st.Dataset, "version", st.Version, "known", st.Known,
		"updated_at", st.UpdatedAt, "age", age, "max_age", s.maxListAge().String())
}

// ListStates reports every dataset's current version and staleness.
func (s *Service) ListStates(ctx context.Context) ([]ListState, error) {
	var out []ListState
	for _, d := range s.datasets() {
		st, err := s.listState(ctx, d)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Service) datasets() []string {
	if s.Datasets.Customer == s.Datasets.Beneficiary {
		return []string{s.Datasets.Beneficiary}
	}
	return []string{s.Datasets.Beneficiary, s.Datasets.Customer}
}

// MaxAge is the configured maximum list age.
func (s *Service) MaxAge() time.Duration { return s.maxListAge() }

// RefreshLists asks the provider for each dataset's version, records
// it, and logs StaleMessage for any stale list. A provider failure is
// returned (and logged by the caller); the last recorded version keeps
// ageing, so an unreachable provider eventually holds payouts.
func (s *Service) RefreshLists(ctx context.Context) error {
	var firstErr error
	for _, d := range s.datasets() {
		v, err := s.Screener.ListVersion(ctx, d)
		if err == nil {
			if v.Dataset == "" {
				v.Dataset = d
			}
			if v.Provider == "" {
				v.Provider = s.Screener.Provider()
			}
			err = s.Store.RecordListVersion(ctx, v, s.now())
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("screening: refresh %s: %w", d, err)
		}
		if _, ferr := s.listFresh(ctx, d); ferr != nil && firstErr == nil {
			firstErr = ferr
		}
	}
	return firstErr
}

// RescreenDue screens one batch of subjects due for day's re-screen and
// returns how many it screened. Zero means the day is done. Customers
// and beneficiaries go to the provider as separate calls (different
// datasets).
func (s *Service) RescreenDue(ctx context.Context, day time.Time, batch int) (int, error) {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	due, err := s.Store.DueForRescreen(ctx, day, batch)
	if err != nil {
		return 0, err
	}
	byKind := map[SubjectKind][]Subject{}
	for _, subj := range due {
		byKind[subj.Kind] = append(byKind[subj.Kind], subj)
	}
	n := 0
	for _, kind := range []SubjectKind{KindCustomer, KindBeneficiary} {
		if len(byKind[kind]) == 0 {
			continue
		}
		done, err := s.screen(ctx, byKind[kind], TriggerDaily, day)
		n += len(done)
		if err != nil {
			return n, err
		}
	}
	if n == 0 && len(due) > 0 {
		// Every due subject was already screened (a race): not progress,
		// but not an error either; DueForRescreen will no longer return them.
		return 0, nil
	}
	return n, nil
}
