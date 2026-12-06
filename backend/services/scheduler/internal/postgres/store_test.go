package postgres

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/scheduler/internal/plan"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SCHEDULER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SCHEDULER_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
}

func newPlan(user string, next time.Time) plan.Plan {
	return plan.Plan{UserID: user, RecipientID: "rec", AmountMinor: 2500, Currency: "EUR", Frequency: plan.Weekly,
		AnchorDay: next.Day(), NextRunAt: next, IdempotencyKey: uuid.NewString()}
}

// Several replicas ticking at once, over several ticks, still make one
// transfer for the period.
func TestRunner_OneTransferPerPeriodAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	store := &Store{Pool: testPool(t)}
	user := "user-" + uuid.NewString()
	due := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	p, err := store.CreatePlan(ctx, newPlan(user, due))
	if err != nil {
		t.Fatal(err)
	}
	// Other tests' plans may be due in the shared database: the counter below
	// only counts keys for this plan.
	var mine atomic.Int32
	exec := execFunc(func(_ context.Context, pl plan.Plan, key string) (string, error) {
		if pl.ID == p.ID {
			mine.Add(1)
		}
		return "tr-" + key, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &plan.Runner{Store: store, Exec: exec, Now: time.Now, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), BatchMax: 1000}
			for j := 0; j < 3; j++ {
				if _, err := r.RunDue(ctx); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if mine.Load() != 1 {
		t.Fatalf("transfers for the period = %d, want 1", mine.Load())
	}
	if tid, outcome, err := store.OccurrenceTransfer(ctx, p.ID, due); err != nil || outcome != "DONE" || tid == "" {
		t.Fatalf("occurrence: %q %q %v", tid, outcome, err)
	}
	got, _ := store.GetPlan(ctx, user, p.ID)
	if !got.NextRunAt.After(time.Now()) {
		t.Fatalf("plan not advanced: %v", got.NextRunAt)
	}
}

type execFunc func(context.Context, plan.Plan, string) (string, error)

func (f execFunc) Place(ctx context.Context, p plan.Plan, key string) (string, error) {
	return f(ctx, p, key)
}

func TestCreatePlan_IsIdempotentAndOwnerScoped(t *testing.T) {
	ctx := context.Background()
	store := &Store{Pool: testPool(t)}
	user := "user-" + uuid.NewString()
	in := newPlan(user, time.Now().UTC().Add(48*time.Hour))
	a, err := store.CreatePlan(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := store.CreatePlan(ctx, in)
	if a.ID != b.ID {
		t.Fatalf("a retried create made a second plan: %s %s", a.ID, b.ID)
	}
	if _, err := store.SetStatus(ctx, "someone-else", a.ID, plan.Paused, time.Time{}); err != ErrNotFound {
		t.Fatalf("another user changed the plan: %v", err)
	}
	if p, err := store.SetStatus(ctx, user, a.ID, plan.Paused, time.Time{}); err != nil || p.Status != plan.Paused {
		t.Fatalf("%v %v", p.Status, err)
	}
	next := time.Now().UTC().Add(72 * time.Hour)
	if p, _ := store.SetStatus(ctx, user, a.ID, plan.Active, next); p.Status != plan.Active || !p.NextRunAt.Equal(next.Truncate(time.Microsecond)) {
		t.Fatalf("resume: %+v", p)
	}
	_, _ = store.SetStatus(ctx, user, a.ID, plan.Cancelled, time.Time{})
	if _, err := store.SetStatus(ctx, user, a.ID, plan.Active, next); err != ErrNotFound {
		t.Fatalf("a cancelled plan came back: %v", err)
	}
	if ps, _ := store.ListPlans(ctx, user); len(ps) != 0 {
		t.Fatalf("cancelled plan listed: %v", ps)
	}
}

func TestAlerts_FireOnceThenStayFired(t *testing.T) {
	ctx := context.Background()
	store := &Store{Pool: testPool(t)}
	user := "user-" + uuid.NewString()
	a, err := store.CreateAlert(ctx, user, 160, true)
	if err != nil {
		t.Fatal(err)
	}
	active, _ := store.ActiveAlerts(ctx)
	found := false
	for _, x := range active {
		found = found || x.ID == a.ID
	}
	if !found {
		t.Fatal("new alert not active")
	}
	if err := store.MarkFired(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	active, _ = store.ActiveAlerts(ctx)
	for _, x := range active {
		if x.ID == a.ID {
			t.Fatal("fired alert is still active")
		}
	}
	list, _ := store.ListAlerts(ctx, user)
	if len(list) != 1 || !list[0].Fired {
		t.Fatalf("%+v", list)
	}
	if err := store.DeleteAlert(ctx, "other", a.ID); err != ErrNotFound {
		t.Fatalf("another user deleted it: %v", err)
	}
	if err := store.DeleteAlert(ctx, user, a.ID); err != nil {
		t.Fatal(err)
	}
}
