package inbox

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Uses the Postgres at OUTBOX_TEST_DATABASE_URL (a login that may create
// databases), in a throwaway database of its own. Skipped when unset.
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
	name := "inbox_it_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
	})
	for _, ddl := range []string{Schema, `CREATE TABLE effects (event_id uuid)`} {
		if _, err := pool.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func effect(m Message) func(context.Context, pgx.Tx) error {
	return func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO effects VALUES ($1)`, m.EventID)
		return err
	}
}

func count(t *testing.T, pool *pgxpool.Pool, table string) int {
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProcess_SameEventManyTimesHasOneEffect(t *testing.T) {
	pool := newTestDB(t)
	m := Message{EventID: uuid.NewString(), EventType: "borderless.events.v1.TransferStatusChanged"}
	for i := range 5 {
		dup, err := Process(context.Background(), pool, "notifications", m, effect(m))
		if err != nil {
			t.Fatal(err)
		}
		if dup != (i > 0) {
			t.Fatalf("delivery %d: duplicate = %v", i, dup)
		}
	}
	if n := count(t, pool, "effects"); n != 1 {
		t.Fatalf("effects = %d, want 1", n)
	}
}

func TestProcess_ConsumersDedupeIndependently(t *testing.T) {
	pool := newTestDB(t)
	m := Message{EventID: uuid.NewString(), EventType: "X"}
	for _, c := range []string{"audit", "notifications"} {
		if dup, err := Process(context.Background(), pool, c, m, effect(m)); err != nil || dup {
			t.Fatalf("%s: dup=%v err=%v", c, dup, err)
		}
	}
	if n := count(t, pool, "effects"); n != 2 {
		t.Fatalf("effects = %d, want 2", n)
	}
}

func TestProcess_FailedHandlerRecordsNothing(t *testing.T) {
	pool := newTestDB(t)
	m := Message{EventID: uuid.NewString(), EventType: "X"}
	_, err := Process(context.Background(), pool, "audit", m, func(ctx context.Context, tx pgx.Tx) error {
		_ = effect(m)(ctx, tx)
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("want handler error")
	}
	if count(t, pool, "inbox") != 0 || count(t, pool, "effects") != 0 {
		t.Fatal("a failed handler left rows behind")
	}
	if dup, err := Process(context.Background(), pool, "audit", m, effect(m)); err != nil || dup {
		t.Fatalf("retry: dup=%v err=%v", dup, err)
	}
}

func TestInbox_IsAppendOnly(t *testing.T) {
	pool := newTestDB(t)
	m := Message{EventID: uuid.NewString(), EventType: "X"}
	if _, err := Process(context.Background(), pool, "audit", m, effect(m)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), "DELETE FROM inbox"); err == nil {
		t.Fatal("delete allowed")
	}
}
