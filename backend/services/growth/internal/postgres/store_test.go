package postgres

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/growth/internal/referral"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("GROWTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GROWTH_TEST_DATABASE_URL not set — skipping Postgres integration test")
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

type allYes struct{}

func (allYes) Verified(context.Context, string) (bool, error)                    { return true, nil }
func (allYes) HasCompletedTransfer(context.Context, string, int64) (bool, error) { return true, nil }

// countLedger stands in for the ledger, which is idempotent on its entry keys;
// the rewards table is the pay-once record this test checks.
type countLedger struct {
	mu sync.Mutex
	tx map[string]int
}

func (l *countLedger) EnsureAccount(_ context.Context, _, id, _, _ string) (string, error) {
	return id, nil
}
func (l *countLedger) Post(_ context.Context, tx string, _ []referral.Entry) error {
	l.mu.Lock()
	l.tx[tx]++
	l.mu.Unlock()
	return nil
}

// Replicas processing at once pay a referral once: one winner settles it, and
// the rewards table holds one row per party.
func TestProcess_PaysOnceAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	store := &Store{Pool: testPool(t)}
	referrer, referee := "u-"+uuid.NewString(), "u-"+uuid.NewString()
	if err := store.CreateCode(ctx, referrer, uuid.NewString()[:8]); err != nil {
		t.Fatal(err)
	}
	r, created, err := store.CreateReferral(ctx, referral.Referral{ID: uuid.NewString(), ReferrerID: referrer, RefereeID: referee, Code: "X", Status: referral.Pending})
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	if again, created, _ := store.CreateReferral(ctx, referral.Referral{ID: uuid.NewString(), ReferrerID: "other", RefereeID: referee, Code: "Y"}); created || again.ID != r.ID {
		t.Fatal("a person was referred twice")
	}
	led := &countLedger{tx: map[string]int{}}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc := &referral.Service{Store: store, KYC: allYes{}, Sends: allYes{}, Ledger: led, Now: time.Now, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			for j := 0; j < 3; j++ {
				if _, err := svc.Process(ctx); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	got, _, _ := store.ReferralOf(ctx, referee)
	if got.Status != referral.Rewarded {
		t.Fatalf("status %s", got.Status)
	}
	if a, _ := store.Earned(ctx, referrer); a != referral.RewardEach {
		t.Fatalf("referrer earned %d", a)
	}
	if b, _ := store.Earned(ctx, referee); b != referral.RewardEach {
		t.Fatalf("referee earned %d", b)
	}
	if n, _ := store.CountRewarded(ctx, referrer); n != 1 {
		t.Fatalf("rewarded count %d", n)
	}
}

func TestCreateCode_CollisionIsReported(t *testing.T) {
	ctx := context.Background()
	store := &Store{Pool: testPool(t)}
	code := uuid.NewString()[:8]
	if err := store.CreateCode(ctx, "a-"+uuid.NewString(), code); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateCode(ctx, "b-"+uuid.NewString(), code); err != referral.ErrCodeTaken {
		t.Fatalf("%v", err)
	}
}
