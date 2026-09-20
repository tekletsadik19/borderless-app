// Integration tests against a real Postgres. Skipped unless
// LEDGER_TEST_DATABASE_URL is set, so `go test ./...` stays fast and
// dependency-free by default; CI and local `make backend-test` runs
// exercise these once the Tilt-managed local Postgres exists (see
// backend/infra/tilt) or against the throwaway container documented
// in this service's README.
package postgres

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/idempotency"
	"github.com/borderless/backend/services/ledger/internal/ledger"
)

// testPool skips the test unless LEDGER_TEST_DATABASE_URL is set,
// otherwise returns a migrated pool connected to it.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEDGER_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}

	ctx := context.Background()
	pool, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPool() error = %v", err)
	}
	t.Cleanup(pool.Close)

	if err := Migrate(pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	return pool
}

func mustIdempotencyKey(t *testing.T) string {
	t.Helper()
	k, err := idempotency.New()
	if err != nil {
		t.Fatalf("idempotency.New() error = %v", err)
	}
	return string(k)
}

func newTestAccount(t *testing.T, repo *Repository, ownerType ledger.OwnerType, accountType ledger.AccountType) string {
	t.Helper()

	id := mustIdempotencyKey(t)
	err := repo.CreateAccount(context.Background(), ledger.Account{
		ID:          id,
		OwnerType:   ownerType,
		Currency:    "EUR", // every test transaction so far is EUR-only; add a param back if that changes
		AccountType: accountType,
	})
	if err != nil {
		t.Fatalf("CreateAccount() error = %v", err)
	}
	return id
}

func TestRepository_PostEntries_BalancedTransaction_Persists(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	repo := NewRepository(pool)
	l := ledger.New(repo)

	senderAccount := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	settlementAccount := newTestAccount(t, repo, ledger.OwnerTypeInternal, ledger.AccountTypeSettlement)

	txID := mustIdempotencyKey(t)
	idemBase := mustIdempotencyKey(t)

	entries := []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: senderAccount, AmountMinorUnits: 20000, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: idemBase + "-debit"},
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: settlementAccount, AmountMinorUnits: 20000, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: idemBase + "-credit"},
	}

	if err := l.Post(ctx, entries); err != nil {
		t.Fatalf("Post() error = %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE transaction_id = $1`, txID).Scan(&count); err != nil {
		t.Fatalf("query count: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 persisted entries, got %d", count)
	}
}

func TestRepository_PostEntries_RetriedIdempotencyKey_DoesNotDuplicate(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	repo := NewRepository(pool)
	l := ledger.New(repo)

	senderAccount := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	settlementAccount := newTestAccount(t, repo, ledger.OwnerTypeInternal, ledger.AccountTypeSettlement)

	txID := mustIdempotencyKey(t)
	idemBase := mustIdempotencyKey(t)
	entries := []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: senderAccount, AmountMinorUnits: 5000, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: idemBase + "-debit"},
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: settlementAccount, AmountMinorUnits: 5000, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: idemBase + "-credit"},
	}

	if err := l.Post(ctx, entries); err != nil {
		t.Fatalf("first Post() error = %v", err)
	}
	if err := l.Post(ctx, entries); err != nil {
		t.Fatalf("retried Post() error = %v, want nil (idempotent no-op)", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE transaction_id = $1`, txID).Scan(&count); err != nil {
		t.Fatalf("query count: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected exactly 2 entries after a retried post, got %d", count)
	}
}

// TestRepository_UnbalancedInsert_RejectedByDatabase bypasses
// ledger.Ledger's own pre-flight validation and inserts an unbalanced
// pair directly through the repository, proving the database
// constraint trigger (migrations/0001_init.up.sql) is a real backstop
// and not just documentation.
func TestRepository_UnbalancedInsert_RejectedByDatabase(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	repo := NewRepository(pool)

	senderAccount := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	settlementAccount := newTestAccount(t, repo, ledger.OwnerTypeInternal, ledger.AccountTypeSettlement)

	txID := mustIdempotencyKey(t)
	idemBase := mustIdempotencyKey(t)
	unbalanced := []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: senderAccount, AmountMinorUnits: 10000, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: idemBase + "-debit"},
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: settlementAccount, AmountMinorUnits: 9999, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: idemBase + "-credit"},
	}

	err := repo.PostEntries(ctx, unbalanced)
	if err == nil {
		t.Fatal("PostEntries() error = nil, want a constraint violation from the balanced-transaction trigger")
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Logf("error was not a *pgx.PgError (still correctly rejected): %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE transaction_id = $1`, txID).Scan(&count); err != nil {
		t.Fatalf("query count: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected the whole transaction to be rolled back, but found %d persisted entries", count)
	}
}

func TestRepository_EnsureAccount_IsIdempotentAcrossCandidateIDs(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	owner := mustIdempotencyKey(t)

	first, err := repo.EnsureAccount(ctx, ledger.Account{ID: mustIdempotencyKey(t), OwnerType: ledger.OwnerTypeInternal, OwnerID: owner, Currency: "EUR", AccountType: ledger.AccountTypeSettlement})
	if err != nil {
		t.Fatalf("first EnsureAccount() error = %v", err)
	}
	second, err := repo.EnsureAccount(ctx, ledger.Account{ID: mustIdempotencyKey(t), OwnerType: ledger.OwnerTypeInternal, OwnerID: owner, Currency: "EUR", AccountType: ledger.AccountTypeSettlement})
	if err != nil {
		t.Fatalf("second EnsureAccount() error = %v", err)
	}
	if first != second {
		t.Fatalf("EnsureAccount() returned %s then %s for one identity, want the same account", first, second)
	}
}
