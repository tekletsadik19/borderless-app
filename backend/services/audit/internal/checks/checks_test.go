package checks

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/audit/internal/audit"
	"github.com/borderless/backend/services/audit/internal/postgres"
	"github.com/borderless/backend/services/audit/internal/testdb"
)

var now = time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)

type fixture struct {
	t       *testing.T
	owner   *pgxpool.Pool
	store   *postgres.Store
	checker *Checker
	logs    *bytes.Buffer
}

func newFixture(t *testing.T) fixture {
	owner, pool := testdb.New(t)
	logs := &bytes.Buffer{}
	store := &postgres.Store{Pool: pool, Now: func() time.Time { return now.Add(-12 * time.Hour) }}
	return fixture{t, owner, store, &Checker{
		Store: store, Logger: slog.New(slog.NewJSONHandler(logs, nil)), Now: func() time.Time { return now },
	}, logs}
}

func (f fixture) append(n int) []audit.Record {
	f.t.Helper()
	out := make([]audit.Record, n)
	for i := range out {
		id, _ := uuid.NewV7()
		r, _, err := f.store.Append(context.Background(), audit.Normalize(audit.Entry{
			ID: id.String(), ActorType: audit.ActorStaff, ActorID: "ops@borderless", Action: "transfer.refund.approved",
			TargetType: "transfer", TargetID: fmt.Sprint("t-", i), Outcome: audit.Succeeded,
		}, now.Add(-12*time.Hour)))
		if err != nil {
			f.t.Fatal(err)
		}
		out[i] = r
	}
	return out
}

func (f fixture) tamper(sql string) {
	f.t.Helper()
	ctx := context.Background()
	tx, err := f.owner.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		f.t.Skipf("cannot bypass triggers with this login: %v", err)
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) tick() *audit.BrokenLink {
	f.t.Helper()
	b, err := f.checker.Tick(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

// The issue's acceptance test: altering any stored record is detected by
// the verification job, and reported where alerting looks.
func TestTick_DetectsAnAlteredRecord(t *testing.T) {
	f := newFixture(t)
	rs := f.append(4)
	if b := f.tick(); b != nil {
		t.Fatalf("intact chain reported broken: %+v", b)
	}
	if !strings.Contains(f.logs.String(), `"msg":"audit chain verified"`) {
		t.Errorf("no verified log:\n%s", f.logs)
	}

	f.tamper(`UPDATE audit_records SET actor_id = 'someone-else' WHERE seq = 2`)
	f.logs.Reset()
	b := f.tick()
	if b == nil || *b != (audit.BrokenLink{Seq: 2, RecordID: rs[1].ID, Reason: audit.BrokenHash}) {
		t.Fatalf("Tick() = %+v, want record 2's hash broken", b)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, `"level":"ERROR","msg":"audit chain broken"`) || !strings.Contains(logs, rs[1].ID) {
		t.Errorf("broken chain not logged with the record:\n%s", logs)
	}
}

// Cutting records off the end leaves a chain that verifies on its own;
// the head the last run verified shows it.
func TestTick_DetectsTheEndCutOff(t *testing.T) {
	f := newFixture(t)
	f.append(3)
	if b := f.tick(); b != nil {
		t.Fatalf("intact chain reported broken: %+v", b)
	}
	f.tamper(`DELETE FROM audit_records WHERE seq = 3`)
	if b := f.tick(); b == nil || *b != (audit.BrokenLink{Seq: 3, Reason: BrokenHeadRewritten}) {
		t.Fatalf("Tick() = %+v, want the verified head reported", b)
	}
	if !strings.Contains(f.logs.String(), `"msg":"audit chain broken"`) {
		t.Errorf("not logged:\n%s", f.logs)
	}
}

func TestTick_AnchorsYesterdaysHeadOncePerDay(t *testing.T) {
	f := newFixture(t)
	rs := f.append(2)
	f.tick()
	f.tick()
	logs := f.logs.String()
	if n := strings.Count(logs, `"msg":"audit chain anchor"`); n != 1 {
		t.Fatalf("%d anchors logged, want 1:\n%s", n, logs)
	}
	if !strings.Contains(logs, `"day":"2026-12-01","head_seq":2,"head_hash":"`+fmt.Sprintf("%x", rs[1].Hash)) {
		t.Errorf("anchor does not name yesterday's closing head:\n%s", logs)
	}
}

func TestTick_OneReplicaAtATime(t *testing.T) {
	f := newFixture(t)
	f.append(1)
	ctx := context.Background()
	conn, err := f.owner.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('audit:checks'))`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('audit:checks'))`) }()
	f.tamper(`UPDATE audit_records SET reason = 'x' WHERE seq = 1`)
	if b := f.tick(); b != nil || f.logs.Len() != 0 {
		t.Fatalf("Tick() ran while another replica held the lock: %+v\n%s", b, f.logs)
	}
}
