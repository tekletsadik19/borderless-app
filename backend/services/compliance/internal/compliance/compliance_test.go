package compliance

import (
	"context"
	"strconv"
	"testing"
	"time"
)

type fakeStore struct {
	stats Stats
	holds map[string]Hold
	calls []string // transferIDs passed to RecordCheck, for assertions
}

func newFakeStore() *fakeStore {
	return &fakeStore{holds: make(map[string]Hold)}
}

func (f *fakeStore) RecordCheck(_ context.Context, transferID, _ string, _ Money, _ Outcome) error {
	f.calls = append(f.calls, transferID)
	return nil
}

func (f *fakeStore) RecentStats(context.Context, string, time.Time) (Stats, error) {
	return f.stats, nil
}

func (f *fakeStore) CreateHold(_ context.Context, h Hold) error {
	f.holds[h.ID] = h
	return nil
}

func (f *fakeStore) GetHold(_ context.Context, id string) (Hold, bool, error) {
	h, found := f.holds[id]
	return h, found, nil
}

func (f *fakeStore) ClearHold(_ context.Context, id, clearedBy string, clearedAt time.Time) (Hold, error) {
	h, found := f.holds[id]
	if !found || h.Outcome != OutcomeHeld {
		return Hold{}, ErrHoldNotClearable
	}
	h.Outcome = OutcomeApproved
	h.ClearedBy = clearedBy
	h.ClearedAt = &clearedAt
	f.holds[id] = h
	return h, nil
}

func sequentialIDs() IDGenerator {
	n := 0
	return func() string {
		n++
		return "hold" + strconv.Itoa(n)
	}
}

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func TestCheckTransfer_SmallAmountNoHistory_Approved(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t1", "user1", Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if result.Outcome != OutcomeApproved {
		t.Fatalf("Outcome = %v, want Approved", result.Outcome)
	}
	if result.HoldID != "" {
		t.Fatal("HoldID set on an approved result")
	}
}

func TestCheckTransfer_OverAmountThreshold_Held(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t2", "user1", Money{AmountMinorUnits: AmountThresholdMinorUnits + 1, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if result.Outcome != OutcomeHeld {
		t.Fatalf("Outcome = %v, want Held", result.Outcome)
	}
	if result.HoldID == "" {
		t.Fatal("HoldID empty on a held result")
	}
	if result.PlainLanguageReason == "" {
		t.Fatal("PlainLanguageReason empty on a held result")
	}
	if !result.EstimatedClearBy.After(time.Now()) {
		t.Fatal("EstimatedClearBy is not in the future")
	}
}

func TestCheckTransfer_AtAmountThreshold_Approved(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t3", "user1", Money{AmountMinorUnits: AmountThresholdMinorUnits, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if result.Outcome != OutcomeApproved {
		t.Fatalf("Outcome = %v, want Approved (exactly at threshold, not over it)", result.Outcome)
	}
}

func TestCheckTransfer_TooManyRecentTransfers_Held(t *testing.T) {
	store := newFakeStore()
	store.stats = Stats{Count: VelocityMaxCount} // already at the limit
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t4", "user1", Money{AmountMinorUnits: 5000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if result.Outcome != OutcomeHeld {
		t.Fatalf("Outcome = %v, want Held (velocity count exceeded)", result.Outcome)
	}
}

func TestCheckTransfer_CumulativeAmountOverLimit_Held(t *testing.T) {
	store := newFakeStore()
	store.stats = Stats{Count: 1, TotalMinorUnits: VelocityMaxTotalMinorUnits - 100}
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t5", "user1", Money{AmountMinorUnits: 200, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if result.Outcome != OutcomeHeld {
		t.Fatalf("Outcome = %v, want Held (cumulative velocity amount exceeded)", result.Outcome)
	}
}

func TestCheckTransfer_RecordsEveryCheck(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))

	if _, err := svc.CheckTransfer(context.Background(), "t6", "user1", Money{AmountMinorUnits: 5000, Currency: "EUR"}); err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}
	if len(store.calls) != 1 || store.calls[0] != "t6" {
		t.Fatalf("RecordCheck calls = %v, want exactly one call for t6", store.calls)
	}
}

func TestClearHold_MovesToApproved(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))

	result, err := svc.CheckTransfer(context.Background(), "t7", "user1", Money{AmountMinorUnits: AmountThresholdMinorUnits + 1, Currency: "EUR"})
	if err != nil {
		t.Fatalf("CheckTransfer() error = %v", err)
	}

	cleared, err := svc.ClearHold(context.Background(), result.HoldID, "ops-alice")
	if err != nil {
		t.Fatalf("ClearHold() error = %v", err)
	}
	if cleared.Outcome != OutcomeApproved {
		t.Fatalf("Outcome after clear = %v, want Approved", cleared.Outcome)
	}
	if cleared.ClearedBy != "ops-alice" {
		t.Fatalf("ClearedBy = %q, want ops-alice", cleared.ClearedBy)
	}
}

func TestClearHold_UnknownID_Errors(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	if _, err := svc.ClearHold(context.Background(), "does-not-exist", "ops-alice"); err == nil {
		t.Fatal("ClearHold() error = nil, want an error for an unknown hold ID")
	}
}

func (f *fakeStore) OpenHolds(_ context.Context, userID string, limit int) ([]Hold, error) {
	var out []Hold
	for _, h := range f.holds {
		if h.Outcome == OutcomeHeld && (userID == "" || h.UserID == userID) && len(out) < limit {
			out = append(out, h)
		}
	}
	return out, nil
}

func TestListOpenHolds_OnlyHeld(t *testing.T) {
	store := newFakeStore()
	store.holds["a"] = Hold{ID: "a", UserID: "u1", Outcome: OutcomeHeld}
	store.holds["b"] = Hold{ID: "b", UserID: "u1", Outcome: OutcomeApproved}
	store.holds["c"] = Hold{ID: "c", UserID: "u2", Outcome: OutcomeHeld}
	svc := New(store, func() string { return "x" }, time.Now)
	all, err := svc.ListOpenHolds(context.Background(), "", 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("all: %v %v", all, err)
	}
	mine, err := svc.ListOpenHolds(context.Background(), "u1", 0)
	if err != nil || len(mine) != 1 || mine[0].ID != "a" {
		t.Fatalf("u1: %v %v", mine, err)
	}
}
