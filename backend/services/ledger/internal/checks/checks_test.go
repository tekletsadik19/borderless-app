package checks

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/ledger/internal/postgres"
)

// newDB creates a throwaway, migrated ledger database on the Postgres at
// LEDGER_TEST_DATABASE_URL (a login that may create databases), so the
// deliberately broken books these tests write never touch another suite.
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEDGER_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "ledger_checks_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	if err := postgres.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

type books struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (b books) account(ownerType, accountType, currency string) string {
	b.t.Helper()
	id := uuid.NewString()
	if _, err := b.pool.Exec(context.Background(),
		`INSERT INTO accounts (id, owner_type, owner_id, currency, account_type) VALUES ($1, $2, $3, $4, $5)`,
		id, ownerType, uuid.NewString(), currency, accountType); err != nil {
		b.t.Fatal(err)
	}
	return id
}

// post writes one balanced two-leg transaction: from is debited, to credited.
func (b books) post(from, to, currency string, amount int64, at time.Time) string {
	b.t.Helper()
	ctx := context.Background()
	dbtx, err := b.pool.Begin(ctx) // both legs in one transaction, as the balance trigger requires
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = dbtx.Rollback(ctx) }()
	tx := uuid.NewString()
	for _, leg := range []struct{ acct, dir string }{{from, "debit"}, {to, "credit"}} {
		if _, err := dbtx.Exec(ctx, `
			INSERT INTO ledger_entries (id, transaction_id, account_id, amount_minor_units, currency, direction, idempotency_key, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			uuid.NewString(), tx, leg.acct, amount, currency, leg.dir, tx+":"+leg.dir, at); err != nil {
			b.t.Fatal(err)
		}
	}
	if err := dbtx.Commit(ctx); err != nil {
		b.t.Fatal(err)
	}
	return tx
}

// postUnbalanced writes a single leg with the triggers bypassed, as a
// hand-run query or a broken migration could.
func (b books) postUnbalanced(acct, currency string, amount int64) string {
	b.t.Helper()
	ctx := context.Background()
	tx, err := b.pool.Begin(ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id := uuid.NewString()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		b.t.Skipf("cannot bypass triggers with this login: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (id, transaction_id, account_id, amount_minor_units, currency, direction, idempotency_key)
		VALUES ($1::uuid, $1::uuid, $2, $3, $4, 'credit', $1::text)`, id, acct, amount, currency); err != nil {
		b.t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		b.t.Fatal(err)
	}
	return id
}

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func TestRun_HealthyBooksPass(t *testing.T) {
	b := books{t, newDB(t)}
	bank, wallet, inflight, settle := b.account("internal", "settlement", "EUR"), b.account("user", "wallet", "EUR"), b.account("user", "suspense", "EUR"), b.account("internal", "settlement", "EUR")
	b.post(bank, wallet, "EUR", 10_000, now.Add(-2*time.Hour))    // top-up
	b.post(wallet, inflight, "EUR", 4_000, now.Add(-time.Hour))   // hold
	b.post(inflight, settle, "EUR", 4_000, now.Add(-time.Minute)) // settled: the hold is empty again

	rep, err := Run(context.Background(), b.pool, now, DefaultStaleHoldAfter)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() {
		t.Fatalf("healthy books reported: %+v", rep)
	}
}

func TestRun_FindsEachKindOfViolation(t *testing.T) {
	b := books{t, newDB(t)}
	bank := b.account("internal", "settlement", "EUR")
	overdrawn := b.account("user", "wallet", "EUR")
	stuck := b.account("user", "suspense", "EUR")
	fresh := b.account("user", "suspense", "EUR")
	settlementCanGoNegative := b.account("internal", "settlement", "ETB")
	fxETB := b.account("internal", "suspense", "ETB")

	b.post(overdrawn, bank, "EUR", 500, now.Add(-time.Hour))                  // a customer below zero
	b.post(bank, stuck, "EUR", 2_000, now.Add(-26*time.Hour))                 // a hold nobody settled or released
	b.post(bank, fresh, "EUR", 1_000, now.Add(-time.Hour))                    // a hold still in its window
	b.post(fxETB, settlementCanGoNegative, "ETB", 9_000, now.Add(-time.Hour)) // internal accounts may be negative
	broken := b.postUnbalanced(bank, "EUR", 300)

	rep, err := Run(context.Background(), b.pool, now, DefaultStaleHoldAfter)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Unbalanced) != 1 || rep.Unbalanced[0].TransactionID != broken || rep.Unbalanced[0].NetMinorUnits != -300 {
		t.Errorf("unbalanced = %+v", rep.Unbalanced)
	}
	if len(rep.NegativeCustomers) != 1 || rep.NegativeCustomers[0].AccountID != overdrawn || rep.NegativeCustomers[0].BalanceMinorUnits != -500 {
		t.Errorf("negative customers = %+v", rep.NegativeCustomers)
	}
	if len(rep.StaleHolds) != 1 || rep.StaleHolds[0].AccountID != stuck || rep.StaleHolds[0].BalanceMinorUnits != 2_000 {
		t.Errorf("stale holds = %+v", rep.StaleHolds)
	}
	if len(rep.CurrencyImbalance) != 1 || rep.CurrencyImbalance[0].Currency != "EUR" {
		t.Errorf("currency imbalance = %+v", rep.CurrencyImbalance)
	}
}

func TestSnapshotTrialBalance_WritesADayOnceAndNeverChangesIt(t *testing.T) {
	b := books{t, newDB(t)}
	ctx := context.Background()
	bank, wallet := b.account("internal", "settlement", "EUR"), b.account("user", "wallet", "EUR")
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	b.post(bank, wallet, "EUR", 7_000, day.Add(10*time.Hour))
	b.post(bank, wallet, "EUR", 1_000, day.Add(30*time.Hour)) // the next day: not in this snapshot

	wrote, err := SnapshotTrialBalance(ctx, b.pool, day.Add(15*time.Hour))
	if err != nil || !wrote {
		t.Fatalf("first snapshot: wrote=%v err=%v", wrote, err)
	}
	rows, err := TrialBalance(ctx, b.pool, day)
	if err != nil {
		t.Fatal(err)
	}
	var debits, credits int64
	for _, r := range rows {
		debits += r.DebitsMinorUnits
		credits += r.CreditsMinorUnits
	}
	if debits != 7_000 || credits != 7_000 || len(rows) != 2 {
		t.Fatalf("trial balance = %+v", rows)
	}

	b.post(bank, wallet, "EUR", 50, day.Add(5*time.Hour)) // a late entry dated inside the day
	if wrote, err := SnapshotTrialBalance(ctx, b.pool, day); err != nil || wrote {
		t.Fatalf("second snapshot of the same day: wrote=%v err=%v", wrote, err)
	}
	if _, err := b.pool.Exec(ctx, `UPDATE trial_balances SET debits_minor_units = 0`); err == nil {
		t.Fatal("a written trial balance was changed")
	}
}

func TestChecker_OneReplicaAtATimeAndViolationsAreLogged(t *testing.T) {
	b := books{t, newDB(t)}
	ctx := context.Background()
	overdrawn, bank := b.account("user", "wallet", "EUR"), b.account("internal", "settlement", "EUR")
	b.post(overdrawn, bank, "EUR", 100, now.Add(-time.Hour))

	var logs bytes.Buffer
	c := &Checker{Pool: b.pool, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Now: func() time.Time { return now }}

	// Another replica holds the lock: this one skips.
	other, err := b.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, `SELECT pg_advisory_lock(hashtext('ledger:checks'))`); err != nil {
		t.Fatal(err)
	}
	if rep, err := c.Tick(ctx); err != nil || !rep.CheckedAt.IsZero() {
		t.Fatalf("ran while another replica held the lock: %+v, %v", rep, err)
	}
	_, _ = other.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('ledger:checks'))`)
	other.Release()

	rep, err := c.Tick(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.NegativeCustomers) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if !strings.Contains(logs.String(), `"msg":"ledger invariant violated"`) || !strings.Contains(logs.String(), `"check":"negative_customer_balance"`) {
		t.Fatalf("violation not logged for alerting: %s", logs.String())
	}
}
