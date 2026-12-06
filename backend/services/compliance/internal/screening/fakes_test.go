package screening

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
)

// memStore is an in-memory Store with the Postgres store's semantics
// (internal/postgres has the integration tests for the real one).
type memStore struct {
	mu         sync.Mutex
	subjects   map[SubjectRef]Subject
	screenings []Screening
	cases      map[string]*Case
	caseOrder  []string
	audited    map[string]bool
	lists      map[string]ListVersion
	failSave   error
}

func newMemStore() *memStore {
	return &memStore{subjects: map[SubjectRef]Subject{}, cases: map[string]*Case{}, audited: map[string]bool{}, lists: map[string]ListVersion{}}
}

func (m *memStore) SaveScreening(_ context.Context, sc Screening) (Screening, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failSave != nil {
		return Screening{}, m.failSave
	}
	ref := sc.Subject.Ref()
	if sc.Trigger == TriggerDaily {
		for _, s := range m.screenings {
			if s.Trigger == TriggerDaily && s.Subject.Ref() == ref && s.RunDate.Equal(sc.RunDate) {
				return Screening{}, ErrAlreadyScreened
			}
		}
	}
	m.subjects[ref] = sc.Subject
	if sc.Outcome.Blocking() {
		joined := false
		for _, id := range m.caseOrder {
			c := m.cases[id]
			if c.Kind == ref.Kind && c.SubjectID == ref.ID && (c.Status == CaseOpen || c.Status == CaseTrueMatch) &&
				rank(c.Severity) >= rank(sc.Outcome) {
				sc.CaseID, joined = c.ID, true
				break
			}
		}
		if !joined {
			discounted := map[string]float64{}
			for _, s := range m.screenings {
				c, ok := m.cases[s.CaseID]
				if !ok || s.Subject.Ref() != ref || c.Status != CaseFalsePositive {
					continue
				}
				for _, mt := range s.Matches {
					if mt.Score > discounted[mt.EntityID] {
						discounted[mt.EntityID] = mt.Score
					}
				}
			}
			if NeedsCase(sc.Thresholds.Flagged(sc.Matches), discounted) {
				sc.CaseID, sc.CaseOpened = uuid.NewString(), true
				m.cases[sc.CaseID] = &Case{
					ID: sc.CaseID, Kind: ref.Kind, SubjectID: ref.ID, OwnerUserID: sc.Subject.OwnerUserID, Severity: sc.Outcome,
					OpenedAt: sc.ScreenedAt, ScreeningID: sc.ID, Matches: sc.Matches, ListVersion: sc.List.Version, Status: CaseOpen,
				}
				m.caseOrder = append(m.caseOrder, sc.CaseID)
			} else {
				sc.Suppressed = true
			}
		}
	}
	m.screenings = append(m.screenings, sc)
	return sc, nil
}

func rank(o Outcome) int {
	switch o {
	case OutcomeHit:
		return 2
	case OutcomePotentialMatch:
		return 1
	}
	return 0
}

func (m *memStore) MarkAudited(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audited[id] = true
	return nil
}

func (m *memStore) Unaudited(_ context.Context, before time.Time, limit int) ([]Screening, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Screening
	for _, s := range m.screenings {
		if !m.audited[s.ID] && s.ScreenedAt.Before(before) && len(out) < limit {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memStore) HasScreening(_ context.Context, ref SubjectRef) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.screenings {
		if s.Subject.Ref() == ref {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) BlockingCases(_ context.Context, refs []SubjectRef) ([]Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Case
	for _, id := range m.caseOrder {
		c := m.cases[id]
		for _, r := range refs {
			if c.Kind == r.Kind && c.SubjectID == r.ID && (c.Status == CaseOpen || c.Status == CaseTrueMatch) {
				out = append(out, *c)
			}
		}
	}
	return out, nil
}

func (m *memStore) ResolveCase(ctx context.Context, id string, st CaseStatus, by, note string, at time.Time, audit func(context.Context, Case) error) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cases[id]
	if !ok {
		return Case{}, ErrCaseNotFound
	}
	if c.Status != CaseOpen {
		return Case{}, ErrCaseDecided
	}
	decided := *c
	decided.Status, decided.DecidedBy, decided.Note, decided.DecidedAt = st, by, note, &at
	if err := audit(ctx, decided); err != nil {
		return Case{}, err
	}
	*c = decided
	return decided, nil
}

func (m *memStore) ListCases(_ context.Context, st CaseStatus, _ string, limit int) ([]Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Case
	for _, id := range m.caseOrder {
		if c := m.cases[id]; c.Status == st && len(out) < limit {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (m *memStore) RecordListVersion(_ context.Context, v ListVersion, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.lists[v.Dataset]; !ok || cur.Version != v.Version {
		m.lists[v.Dataset] = v
	}
	return nil
}

func (m *memStore) CurrentListVersion(_ context.Context, d string) (ListVersion, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.lists[d]
	return v, ok, nil
}

func (m *memStore) DueForRescreen(_ context.Context, day time.Time, limit int) ([]Subject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Subject
	for ref, subj := range m.subjects {
		done := false
		for _, s := range m.screenings {
			if s.Trigger == TriggerDaily && s.Subject.Ref() == ref && s.RunDate.Equal(day) {
				done = true
			}
		}
		if !done {
			out = append(out, subj)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) count(trigger Trigger) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.screenings {
		if s.Trigger == trigger {
			n++
		}
	}
	return n
}

// fakeScreener scores names from a fixed table; unknown names are clear.
type fakeScreener struct {
	mu      sync.Mutex
	scores  map[string]float64 // name -> score of entity "E-<name>"
	err     error
	failAt  int // fail the n-th Screen call (1-based); 0 never
	calls   int
	version ListVersion
	queries [][]Query
}

func (f *fakeScreener) Provider() string { return "fake" }

func (f *fakeScreener) ListVersion(context.Context, string) (ListVersion, error) {
	if f.err != nil {
		return ListVersion{}, f.err
	}
	return f.version, nil
}

func (f *fakeScreener) Screen(_ context.Context, dataset string, qs []Query) ([]Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.queries = append(f.queries, qs)
	if f.err != nil || f.calls == f.failAt {
		return nil, fmt.Errorf("%w: fake down", ErrUnavailable)
	}
	out := make([]Result, len(qs))
	for i, q := range qs {
		out[i].List = f.version
		out[i].List.Dataset = dataset
		for _, n := range q.Names {
			if s, ok := f.scores[n]; ok {
				out[i].Matches = append(out[i].Matches, Match{EntityID: "E-" + n, Caption: n, Score: s})
			}
		}
	}
	return out, nil
}

type fakeAudit struct {
	mu      sync.Mutex
	err     error
	entries []*auditv1.Entry
}

func (a *fakeAudit) Record(_ context.Context, e *auditv1.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, e)
	return nil
}

func (a *fakeAudit) setErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

type fixedLocker struct{ held bool }

func (l *fixedLocker) TryLock(context.Context, string) (func(), bool, error) {
	if l.held {
		return nil, false, nil
	}
	return func() {}, true, nil
}

var errAuditDown = errors.New("audit down")

var testNow = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func newTestService() (*Service, *memStore, *fakeScreener, *fakeAudit) {
	store := newMemStore()
	scr := &fakeScreener{scores: map[string]float64{}, version: ListVersion{Version: "v1", UpdatedAt: testNow.Add(-2 * time.Hour), Provider: "fake"}}
	aud := &fakeAudit{}
	n := 0
	return &Service{
		Screener: scr, Store: store, Audit: aud, Thresholds: DefaultThresholds, Datasets: DefaultDatasets,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:    func() time.Time { return testNow },
		NewID:  uuid.NewString,
		NewAuditID: func() string {
			n++
			return uuid.Must(uuid.NewV7()).String()
		},
	}, store, scr, aud
}
