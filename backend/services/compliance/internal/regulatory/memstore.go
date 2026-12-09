package regulatory

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"
)

type MemStore struct {
	mu     sync.Mutex
	rows   map[string]Obligation
	events []Event
}

func NewMemStore() *MemStore { return &MemStore{rows: map[string]Obligation{}} }

var _ Store = (*MemStore)(nil)

func key(id string, version int) string { return id + "\x00" + strconv.Itoa(version) }

func (m *MemStore) Put(_ context.Context, o Obligation) error {
	if err := Validate(o); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(o.ID, o.Version)
	if _, ok := m.rows[k]; ok {
		return ErrExists
	}
	m.rows[k] = o
	return nil
}

func (m *MemStore) AddEvent(_ context.Context, e Event) error {
	if err := ValidateEvent(e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[key(e.ObligationID, e.Version)]; !ok {
		return ErrInvalid
	}
	m.events = append(m.events, e)
	return nil
}

func (m *MemStore) Get(_ context.Context, id string, version int) (Obligation, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.rows[key(id, version)]
	return o, ok, nil
}

func (m *MemStore) Due(_ context.Context, now time.Time, limit int) ([]Obligation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Obligation
	for _, o := range m.rows {
		if o.Status != StatusRetired && !o.ReviewDueAt.After(now) {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReviewDueAt.Before(out[j].ReviewDueAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
