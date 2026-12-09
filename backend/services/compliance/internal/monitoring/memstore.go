package monitoring

import (
	"context"
	"sync"
	"time"
)

// MemStore is an in-memory Store for the backtest harness and tests. It
// behaves like the Postgres one: one event and one case per transfer.
type MemStore struct {
	mu      sync.Mutex
	events  []memEvent
	cases   map[string]Case // by transfer
	byID    map[string]Case
	log     map[string][]CaseEvent
	reports map[string]Report
}

type memEvent struct {
	t  Transfer
	at time.Time
}

// NewMemStore returns an empty MemStore.
func NewMemStore() *MemStore {
	return &MemStore{cases: map[string]Case{}, byID: map[string]Case{}, log: map[string][]CaseEvent{}, reports: map[string]Report{}}
}

var _ Store = (*MemStore)(nil)

// Facts implements Store.
func (m *MemStore) Facts(_ context.Context, t Transfer, now time.Time) (Facts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := Facts{Now: now, Transfer: t}
	senders := map[string]bool{}
	for _, e := range m.events {
		if e.t.ID == t.ID {
			continue
		}
		if e.t.UserID == t.UserID {
			if now.Sub(e.at) <= 72*time.Hour {
				f.Recent = append(f.Recent, Event{TransferID: e.t.ID, AmountMinor: e.t.AmountMinor, Payee: e.t.Payee, At: e.at})
			}
			if t.Payee != "" && e.t.Payee == t.Payee {
				f.PayeeKnown = true
			}
		} else if t.Payee != "" && e.t.Payee == t.Payee && now.Sub(e.at) <= 7*24*time.Hour {
			senders[e.t.UserID] = true
		}
	}
	f.SendersToPayee = len(senders)
	for _, c := range m.cases {
		if c.UserID == t.UserID && c.TransferID != t.ID && now.Sub(c.OpenedAt) <= 90*24*time.Hour {
			f.PriorCases++
		}
	}
	return f, nil
}

// RecordEvent implements Store.
func (m *MemStore) RecordEvent(_ context.Context, t Transfer, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.events {
		if e.t.ID == t.ID {
			return nil
		}
	}
	m.events = append(m.events, memEvent{t: t, at: now})
	return nil
}

// OpenCase implements Store.
func (m *MemStore) OpenCase(_ context.Context, c Case) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if have, ok := m.cases[c.TransferID]; ok {
		return have, nil
	}
	m.cases[c.TransferID], m.byID[c.ID] = c, c
	m.log[c.ID] = []CaseEvent{{CaseID: c.ID, Kind: EventOpened, Actor: "system", At: c.OpenedAt}}
	return c, nil
}

// AddCaseEvent implements Store.
func (m *MemStore) AddCaseEvent(_ context.Context, e CaseEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log[e.CaseID] = append(m.log[e.CaseID], e)
	return nil
}

// CaseEvents implements Store.
func (m *MemStore) CaseEvents(_ context.Context, id string) ([]CaseEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]CaseEvent(nil), m.log[id]...), nil
}

// GetCase implements Store.
func (m *MemStore) GetCase(_ context.Context, id string) (Case, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.byID[id]
	return c, ok, nil
}

// FileReport implements Store atomically under the in-memory lock.
func (m *MemStore) FileReport(_ context.Context, r Report) (Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.reports[r.IdempotencyKey]; ok {
		if existing.CaseID != r.CaseID || existing.UserID != r.UserID || existing.Narrative != r.Narrative || existing.FiledBy != r.FiledBy {
			return Report{}, ErrReportKeyConflict
		}
		return existing, nil
	}
	for _, existing := range m.reports {
		if existing.CaseID == r.CaseID {
			return Report{}, ErrReportExists
		}
	}
	if CaseStatus(m.log[r.CaseID]) == StatusClosed {
		return Report{}, ErrCaseClosed
	}
	m.reports[r.IdempotencyKey] = r
	m.log[r.CaseID] = append(m.log[r.CaseID], CaseEvent{CaseID: r.CaseID, Kind: EventClosed, Actor: r.FiledBy, Note: "STR filed", Disposition: ReportFiled, At: r.FiledAt})
	return r, nil
}
