package outbox

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newTestDB creates a throwaway database with the outbox schema on the
// Postgres at OUTBOX_TEST_DATABASE_URL (a login that may create
// databases). Skipped when unset.
func newTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("OUTBOX_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("OUTBOX_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "outbox_it_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
	})
	if _, err := pool.Exec(ctx, Schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return pool
}

func ev(aggregate, typ string) Event {
	return Event{ID: uuid.Must(uuid.NewV7()).String(), AggregateType: "transfer", AggregateID: aggregate, EventType: typ,
		Payload: []byte(typ), Headers: map[string]string{"simulated": "true"}}
}

func TestPgStore_OnlyCommittedEventsArePublished_InOrder(t *testing.T) {
	pool := newTestDB(t)
	ctx := context.Background()
	store := &PgStore{Pool: pool}

	// Committed with its business write.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, second := ev("t1", "Created"), ev("t1", "Completed")
	for _, e := range []Event{first, second} {
		if err := store.Insert(ctx, tx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// Rolled back: must never be published.
	tx, _ = pool.Begin(ctx)
	if err := store.Insert(ctx, tx, ev("t2", "Ghost")); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)

	pub := &fakePublisher{}
	n, err := (&Relay{Store: store, Publisher: pub}).PollOnce(ctx)
	if err != nil || n != 2 {
		t.Fatalf("PollOnce = %d, %v; want 2", n, err)
	}
	if pub.got[0].ID != first.ID || pub.got[1].ID != second.ID {
		t.Fatalf("order = %s,%s", pub.got[0].EventType, pub.got[1].EventType)
	}
	if pub.got[0].Headers["simulated"] != "true" {
		t.Fatalf("headers lost: %v", pub.got[0].Headers)
	}
	if n, _ := (&Relay{Store: store, Publisher: pub}).PollOnce(ctx); n != 0 {
		t.Fatalf("republished %d events", n)
	}
	if age, err := store.OldestUnpublished(ctx); err != nil || age != 0 {
		t.Fatalf("lag = %v, %v; want 0", age, err)
	}
}

func TestPgStore_InsertIsIdempotentOnID(t *testing.T) {
	pool := newTestDB(t)
	ctx := context.Background()
	e := ev("t1", "Completed")
	for range 3 {
		if err := Insert(ctx, pool, e); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n)
	if n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
}

func TestPgStore_FailedPublishKeepsEventsAndReportsLag(t *testing.T) {
	pool := newTestDB(t)
	ctx := context.Background()
	store := &PgStore{Pool: pool}
	if err := Insert(ctx, pool, ev("t1", "Completed")); err != nil {
		t.Fatal(err)
	}
	_, err := store.Claim(ctx, 10, func(context.Context, []Event) error { return errors.New("down") })
	if err == nil {
		t.Fatal("want publish error")
	}
	if age, _ := store.OldestUnpublished(ctx); age <= 0 {
		t.Fatalf("lag = %v, want > 0 while unpublished", age)
	}
}

func TestPgStore_RowsAreAppendOnly(t *testing.T) {
	pool := newTestDB(t)
	ctx := context.Background()
	e := ev("t1", "Completed")
	if err := Insert(ctx, pool, e); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE outbox SET payload = 'x' WHERE id = $1", e.ID); err == nil {
		t.Fatal("payload update allowed")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM outbox"); err == nil {
		t.Fatal("delete allowed")
	}
	if _, err := pool.Exec(ctx, "UPDATE outbox SET published_at = now() WHERE id = $1", e.ID); err != nil {
		t.Fatalf("stamping published_at refused: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE outbox SET published_at = now() WHERE id = $1", e.ID); err == nil {
		t.Fatal("published_at changed twice")
	}
}

func TestPgStore_ConcurrentRelaysPublishEachEventOnce(t *testing.T) {
	pool := newTestDB(t)
	ctx := context.Background()
	const total = 300
	for i := range total {
		if err := Insert(ctx, pool, ev("t"+string(rune('a'+i%5)), "E")); err != nil {
			t.Fatal(err)
		}
	}
	pub := &fakePublisher{}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &Relay{Store: &PgStore{Pool: pool}, Publisher: pub, BatchSize: 7}
			for {
				pub.mu.Lock()
				done := len(pub.got) >= total
				pub.mu.Unlock()
				if done {
					return
				}
				if _, err := r.PollOnce(ctx); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, e := range pub.got {
		if seen[e.ID] {
			t.Fatalf("event %s published twice", e.ID)
		}
		seen[e.ID] = true
	}
	if len(seen) != total {
		t.Fatalf("published %d distinct, want %d", len(seen), total)
	}
}
