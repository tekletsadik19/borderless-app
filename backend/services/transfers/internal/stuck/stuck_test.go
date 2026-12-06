package stuck

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/borderless/backend/services/transfers/internal/saga"
)

type fakeSource struct {
	running []Execution
	err     error
}

func (f *fakeSource) Running(context.Context, int) ([]Execution, error) { return f.running, f.err }

func TestScan_FindsTransfersOverTheirStepLimitLongestFirst(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	src := &fakeSource{running: []Execution{
		{TransferID: "fresh", Status: saga.StatusPayoutPending, StepStartedAt: now.Add(-time.Minute)},
		{TransferID: "payout-slow", UserID: "u1", Status: saga.StatusPayoutPending, StepStartedAt: now.Add(-40 * time.Minute)},
		{TransferID: "payin-slower", UserID: "u2", Status: saga.StatusPayInPending, StepStartedAt: now.Add(-2 * time.Hour)},
		{TransferID: "in-review-ok", Status: saga.StatusComplianceReview, StepStartedAt: now.Add(-3 * time.Hour)}, // under the 6h review limit
		{TransferID: "in-review-late", Status: saga.StatusComplianceReview, StepStartedAt: now.Add(-7 * time.Hour)},
		{TransferID: "unwatched", Status: saga.StatusCompleted, StepStartedAt: now.Add(-100 * time.Hour)},
	}}
	w := &Watchdog{Source: src, Now: func() time.Time { return now }}
	got, err := w.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.TransferID)
	}
	want := []string{"in-review-late", "payin-slower", "payout-slow"}
	if len(ids) != 3 || ids[0] != want[0] || ids[1] != want[1] || ids[2] != want[2] {
		t.Fatalf("stuck = %v, want %v", ids, want)
	}
	if got[2].UserID != "u1" || got[2].Limit != 15*time.Minute || got[2].StuckFor != 40*time.Minute {
		t.Fatalf("detail = %+v", got[2])
	}
	if len(w.Latest()) != 3 {
		t.Fatal("Latest should hold the last scan")
	}
}

// A transfer is escalated once when it becomes stuck, not on every scan, and
// again if it recovers and sticks again.
func TestScan_EscalatesOncePerSticking(t *testing.T) {
	now := time.Now()
	slow := Execution{TransferID: "t1", Status: saga.StatusPayoutPending, StepStartedAt: now.Add(-time.Hour)}
	src := &fakeSource{running: []Execution{slow}}
	var escalated []string
	w := &Watchdog{Source: src, Now: func() time.Time { return now }, Escalate: func(s Stuck) { escalated = append(escalated, s.TransferID) }}

	for range 3 {
		if _, err := w.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(escalated) != 1 {
		t.Fatalf("escalated %d times for one sticking", len(escalated))
	}
	src.running = nil // recovered
	_, _ = w.Scan(context.Background())
	src.running = []Execution{slow}
	_, _ = w.Scan(context.Background())
	if len(escalated) != 2 {
		t.Fatalf("a second sticking should escalate again: %d", len(escalated))
	}
}

func TestScan_SourceErrorIsAnError(t *testing.T) {
	w := &Watchdog{Source: &fakeSource{err: errors.New("temporal down")}, Now: time.Now}
	if _, err := w.Scan(context.Background()); err == nil {
		t.Fatal("a scan that could not look must not report 'nothing stuck'")
	}
}

func TestEveryWatchedStepHasALimit(t *testing.T) {
	for _, s := range []saga.Status{saga.StatusQuoteReserved, saga.StatusComplianceReview, saga.StatusPayInPending, saga.StatusPayInSettled, saga.StatusPayoutPending} {
		if Limits[s] <= 0 {
			t.Errorf("no limit for %s", s)
		}
	}
}
