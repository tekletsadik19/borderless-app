package plan

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNext_MonthlyKeepsItsAnchorDay(t *testing.T) {
	cur := d("2027-01-31T09:00:00Z")
	var got []string
	for i := 0; i < 4; i++ {
		cur, _ = Next(cur, Monthly, 31)
		got = append(got, cur.Format("2006-01-02"))
	}
	want := []string{"2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if n, _ := Next(d("2027-12-15T00:00:00Z"), Monthly, 15); n.Format("2006-01-02") != "2028-01-15" {
		t.Fatalf("year roll: %v", n)
	}
	if n, _ := Next(d("2027-01-01T00:00:00Z"), Biweekly, 1); n.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("biweekly: %v", n)
	}
	if _, err := Next(cur, Frequency("DAILY"), 1); err == nil {
		t.Fatal("unknown frequency accepted")
	}
}

func TestNextAfter_SkipsMissedPeriods(t *testing.T) {
	n, _ := NextAfter(d("2027-01-01T08:00:00Z"), d("2027-01-30T00:00:00Z"), Weekly, 1)
	if n.Format("2006-01-02") != "2027-02-05" {
		t.Fatalf("%v", n)
	}
}

// memStore is the Store's contract in memory.
type memStore struct {
	plans       map[string]*Plan
	occurrences map[string]Outcome
	retries     []time.Duration
}

func newMem(p ...Plan) *memStore {
	m := &memStore{plans: map[string]*Plan{}, occurrences: map[string]Outcome{}}
	for i := range p {
		c := p[i]
		m.plans[c.ID] = &c
	}
	return m
}

func (m *memStore) ClaimDue(_ context.Context, now time.Time, _ time.Duration, _ int) ([]Plan, error) {
	var out []Plan
	for _, p := range m.plans {
		if p.Status == Active && !p.NextRunAt.After(now) {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (m *memStore) Complete(_ context.Context, p Plan, at time.Time, o Outcome, _, _ string, next time.Time, pause string) error {
	key := OccurrenceKey(p.ID, at)
	if _, dup := m.occurrences[key]; !dup {
		m.occurrences[key] = o
	}
	if cur := m.plans[p.ID]; cur.NextRunAt.Equal(at) && cur.Status == Active {
		cur.NextRunAt = next
		cur.Attempts = 0
		if o == Done {
			cur.ConsecutiveSkips = 0
		} else {
			cur.ConsecutiveSkips++
		}
		if pause != "" {
			cur.Status, cur.PausedReason = Paused, pause
		}
	}
	return nil
}

func (m *memStore) Retry(_ context.Context, p Plan, delay time.Duration, _ time.Time) error {
	m.plans[p.ID].Attempts++
	m.retries = append(m.retries, delay)
	return nil
}

type fakeExec struct {
	keys []string
	err  error
}

func (f *fakeExec) Place(_ context.Context, _ Plan, key string) (string, error) {
	f.keys = append(f.keys, key)
	if f.err != nil {
		return "", f.err
	}
	return "tr-" + key, nil
}

type fakeNotify struct{ reasons []string }

func (f *fakeNotify) Skipped(_ context.Context, _ Plan, _ time.Time, reason string) error {
	f.reasons = append(f.reasons, reason)
	return nil
}

func runner(m *memStore, e *fakeExec, n *fakeNotify, now time.Time) *Runner {
	return &Runner{Store: m, Exec: e, Notify: n, Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func basePlan() Plan {
	return Plan{ID: "p1", UserID: "u", RecipientID: "r", AmountMinor: 5000, Currency: "EUR", Frequency: Weekly, AnchorDay: 1,
		Status: Active, NextRunAt: d("2027-01-04T09:00:00Z")}
}

// The point of the service: a plan makes one transfer per period, however
// often the runner fires.
func TestRunDue_OneTransferPerPeriod(t *testing.T) {
	m, e := newMem(basePlan()), &fakeExec{}
	now := d("2027-01-04T09:00:30Z")
	r := runner(m, e, &fakeNotify{}, now)
	for i := 0; i < 3; i++ { // three ticks, or three replicas
		if _, err := r.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.keys) != 1 {
		t.Fatalf("transfers = %d, want 1: %v", len(e.keys), e.keys)
	}
	if got := m.plans["p1"].NextRunAt; !got.Equal(d("2027-01-11T09:00:00Z")) {
		t.Fatalf("next = %v", got)
	}
	// a week later, one more, with a different key
	r.Now = func() time.Time { return d("2027-01-11T09:01:00Z") }
	_, _ = r.RunDue(context.Background())
	if len(e.keys) != 2 || e.keys[0] == e.keys[1] {
		t.Fatalf("keys = %v", e.keys)
	}
}

func TestRunDue_LateOccurrenceIsSkippedNotSent(t *testing.T) {
	m, e, n := newMem(basePlan()), &fakeExec{}, &fakeNotify{}
	_, _ = runner(m, e, n, d("2027-01-20T09:00:00Z")).RunDue(context.Background())
	if len(e.keys) != 0 {
		t.Fatal("a transfer meant for weeks ago was sent")
	}
	if len(n.reasons) != 1 {
		t.Fatalf("no notice: %v", n.reasons)
	}
	if got := m.plans["p1"].NextRunAt; !got.After(d("2027-01-20T09:00:00Z")) {
		t.Fatalf("plan not moved to the future: %v", got)
	}
}

func TestRunDue_RefusalSkipsAndThreeInARowPause(t *testing.T) {
	m, e, n := newMem(basePlan()), &fakeExec{err: ErrRefused{Reason: "there was not enough money in your wallet"}}, &fakeNotify{}
	now := d("2027-01-04T09:00:30Z")
	for i := 0; i < 3; i++ {
		_, _ = runner(m, e, n, now).RunDue(context.Background())
		now = now.AddDate(0, 0, 7)
	}
	p := m.plans["p1"]
	if p.Status != Paused || p.PausedReason == "" || len(n.reasons) != 3 {
		t.Fatalf("status=%s reason=%q notices=%d", p.Status, p.PausedReason, len(n.reasons))
	}
	before := len(e.keys)
	_, _ = runner(m, e, n, now.AddDate(0, 0, 7)).RunDue(context.Background())
	if len(e.keys) != before {
		t.Fatal("a paused plan ran")
	}
}

func TestRunDue_TransientErrorRetriesWithBackoffThenGivesUp(t *testing.T) {
	m, e, n := newMem(basePlan()), &fakeExec{err: errors.New("unavailable")}, &fakeNotify{}
	now := d("2027-01-04T09:00:30Z")
	for i := 0; i < MaxAttempts; i++ {
		_, _ = runner(m, e, n, now).RunDue(context.Background())
	}
	if len(m.retries) != MaxAttempts-1 || m.retries[0] != time.Minute || m.retries[1] != 2*time.Minute {
		t.Fatalf("retries = %v", m.retries)
	}
	if len(n.reasons) != 1 || !m.plans["p1"].NextRunAt.After(now) {
		t.Fatalf("not given up: notices=%v next=%v", n.reasons, m.plans["p1"].NextRunAt)
	}
}

type fakeAlerts struct {
	active []Alert
	fired  []string
}

func (f *fakeAlerts) ActiveAlerts(context.Context) ([]Alert, error) { return f.active, nil }
func (f *fakeAlerts) MarkFired(_ context.Context, id string) error {
	f.fired = append(f.fired, id)
	return nil
}

type fixedRate float64

func (r fixedRate) Rate(context.Context) (float64, error) { return float64(r), nil }

type rateNotify struct {
	sent []string
	err  error
}

func (r *rateNotify) RateReached(_ context.Context, a Alert, _ float64) error {
	if r.err != nil {
		return r.err
	}
	r.sent = append(r.sent, a.ID)
	return nil
}

func TestAlerts_FireOnlyWhenReached(t *testing.T) {
	store := &fakeAlerts{active: []Alert{
		{ID: "above-hit", TargetRate: 150, NotifyAbove: true},
		{ID: "above-miss", TargetRate: 160, NotifyAbove: true},
		{ID: "below-hit", TargetRate: 155, NotifyAbove: false},
		{ID: "below-miss", TargetRate: 140, NotifyAbove: false},
	}}
	n := &rateNotify{}
	a := &Alerts{Store: store, Rates: fixedRate(152.5), Notify: n, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	got, err := a.Evaluate(context.Background())
	if err != nil || got != 2 || len(store.fired) != 2 || n.sent[0] != "above-hit" || n.sent[1] != "below-hit" {
		t.Fatalf("fired=%d %v sent=%v err=%v", got, store.fired, n.sent, err)
	}
}

func TestAlerts_NotMarkedFiredWhenThePushFails(t *testing.T) {
	store := &fakeAlerts{active: []Alert{{ID: "a", TargetRate: 100, NotifyAbove: true}}}
	a := &Alerts{Store: store, Rates: fixedRate(150), Notify: &rateNotify{err: errors.New("down")}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if n, _ := a.Evaluate(context.Background()); n != 0 || len(store.fired) != 0 {
		t.Fatalf("fired despite a failed push: %d %v", n, store.fired)
	}
}
