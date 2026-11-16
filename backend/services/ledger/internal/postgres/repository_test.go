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
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/idempotency"
	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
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

	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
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

// fundedPair builds a wallet -> savings move guarded by
// RequireSufficientFunds on the debit.
func guardedMove(t *testing.T, from, to string, amount int64, key string) []ledger.Entry {
	t.Helper()
	tx := mustIdempotencyKey(t)
	return []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: tx, AccountID: from, AmountMinorUnits: amount, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: key + "-out", RequireSufficientFunds: true},
		{ID: mustIdempotencyKey(t), TransactionID: tx, AccountID: to, AmountMinorUnits: amount, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: key + "-in"},
	}
}

// fund credits an account from an internal source.
func fund(t *testing.T, l *ledger.Ledger, repo *Repository, account string, amount int64) {
	t.Helper()
	source := newTestAccount(t, repo, ledger.OwnerTypeInternal, ledger.AccountTypeSettlement)
	tx, key := mustIdempotencyKey(t), mustIdempotencyKey(t)
	err := l.Post(context.Background(), []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: tx, AccountID: source, AmountMinorUnits: amount, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: key + "-d"},
		{ID: mustIdempotencyKey(t), TransactionID: tx, AccountID: account, AmountMinorUnits: amount, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: key + "-c"},
	})
	if err != nil {
		t.Fatalf("fund() error = %v", err)
	}
}

func TestRepository_RequireSufficientFunds_RejectsOverdrawAndPostsNothing(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	l := ledger.New(repo)

	wallet := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	savings := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeSavings)
	fund(t, l, repo, wallet, 5000)

	entries := guardedMove(t, wallet, savings, 5001, "over")
	if err := l.Post(ctx, entries); !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("Post() error = %v, want ErrInsufficientFunds", err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE transaction_id = $1`, entries[0].TransactionID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d entries persisted for a rejected posting, want 0", n)
	}

	// Exactly the balance is allowed.
	if err := l.Post(ctx, guardedMove(t, wallet, savings, 5000, "exact")); err != nil {
		t.Fatalf("Post(exact balance) error = %v", err)
	}
}

func TestRepository_RequireSufficientFunds_RetryOfPostedEntryIsNotRejected(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	l := ledger.New(repo)

	wallet := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	savings := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeSavings)
	fund(t, l, repo, wallet, 5000)

	entries := guardedMove(t, wallet, savings, 5000, "retry")
	if err := l.Post(ctx, entries); err != nil {
		t.Fatalf("first Post() error = %v", err)
	}
	// The wallet is now empty; replaying the same posting must still
	// succeed as a no-op, not fail the funds check.
	if err := l.Post(ctx, entries); err != nil {
		t.Fatalf("replayed Post() error = %v, want nil", err)
	}
}

// Ten simultaneous 3,000 debits against 10,000: exactly three can pass.
// This is the race the account row lock exists to prevent.
func TestRepository_RequireSufficientFunds_ConcurrentNeverOverdraws(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	l := ledger.New(repo)

	wallet := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	savings := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeSavings)
	fund(t, l, repo, wallet, 10000)

	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Post(ctx, guardedMove(t, wallet, savings, 3000, mustIdempotencyKey(t))); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()

	if ok.Load() != 3 {
		t.Fatalf("%d debits passed, want exactly 3", ok.Load())
	}
	var balance int64
	_ = pool.QueryRow(ctx, `SELECT COALESCE(SUM(CASE direction WHEN 'credit' THEN amount_minor_units ELSE -amount_minor_units END),0) FROM ledger_entries WHERE account_id = $1`, wallet).Scan(&balance)
	if balance != 1000 {
		t.Fatalf("wallet balance = %d, want 1000", balance)
	}
}

func TestRepository_ListBalances_CreditsMinusDebitsPerCurrency(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	l := ledger.New(repo)

	owner := uuid.NewString()
	wallet, err := repo.EnsureAccount(ctx, ledger.Account{ID: uuid.NewString(), OwnerType: ledger.OwnerTypeUser, OwnerID: owner, Currency: "EUR", AccountType: ledger.AccountTypeWallet})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureAccount(ctx, ledger.Account{ID: uuid.NewString(), OwnerType: ledger.OwnerTypeUser, OwnerID: owner, Currency: "SEK", AccountType: ledger.AccountTypeWallet}); err != nil {
		t.Fatal(err)
	}
	fund(t, l, repo, wallet, 8000) // credits the wallet 8000 from a fresh settlement account

	got, err := l.ListBalances(ctx, ledger.OwnerTypeUser, owner, ledger.AccountTypeWallet)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (ledger.AccountBalance{Currency: "EUR", BalanceMinorUnits: 8000}) || got[1] != (ledger.AccountBalance{Currency: "SEK"}) {
		t.Fatalf("ListBalances() = %v, want EUR 8000 then SEK 0", got)
	}

	// Read-only: an owner with no accounts gets nothing, and none are created.
	none, err := l.ListBalances(ctx, ledger.OwnerTypeUser, uuid.NewString(), ledger.AccountTypeWallet)
	if err != nil || len(none) != 0 {
		t.Fatalf("ListBalances(unknown owner) = %v, %v; want empty", none, err)
	}
}

// The append-only rule is enforced by Postgres itself (migration 0004),
// not by the repository never issuing these statements.
func TestRepository_LedgerEntries_AreAppendOnlyInTheDatabase(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	repo := NewRepository(pool)

	senderAccount := newTestAccount(t, repo, ledger.OwnerTypeUser, ledger.AccountTypeWallet)
	settlementAccount := newTestAccount(t, repo, ledger.OwnerTypeInternal, ledger.AccountTypeSettlement)

	txID := mustIdempotencyKey(t)
	idemBase := mustIdempotencyKey(t)
	entries := []ledger.Entry{
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: senderAccount, AmountMinorUnits: 10000, Currency: "EUR", Direction: ledger.Debit, IdempotencyKey: idemBase + "-debit"},
		{ID: mustIdempotencyKey(t), TransactionID: txID, AccountID: settlementAccount, AmountMinorUnits: 10000, Currency: "EUR", Direction: ledger.Credit, IdempotencyKey: idemBase + "-credit"},
	}
	if err := repo.PostEntries(ctx, entries); err != nil {
		t.Fatalf("PostEntries() error = %v", err)
	}

	for name, stmt := range map[string]string{
		"UPDATE":   `UPDATE ledger_entries SET amount_minor_units = 1 WHERE transaction_id = '` + txID + `'`,
		"DELETE":   `DELETE FROM ledger_entries WHERE transaction_id = '` + txID + `'`,
		"TRUNCATE": `TRUNCATE ledger_entries`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("%s on ledger_entries succeeded, want it rejected as append-only", name)
		}
	}

	var count int
	var total int64
	if err := pool.QueryRow(ctx,
		`SELECT count(*), COALESCE(sum(amount_minor_units), 0) FROM ledger_entries WHERE transaction_id = $1`, txID,
	).Scan(&count, &total); err != nil {
		t.Fatalf("query entries: %v", err)
	}
	if count != 2 || total != 20000 {
		t.Fatalf("entries after rejected mutations = %d rows totalling %d, want 2 rows totalling 20000", count, total)
	}
}
