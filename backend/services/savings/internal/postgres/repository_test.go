// Integration tests against a real Postgres. Skipped unless
// SAVINGS_TEST_DATABASE_URL is set, so `go test ./...` stays fast and
// dependency-free by default.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/savings/internal/savings"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SAVINGS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SAVINGS_TEST_DATABASE_URL not set — skipping Postgres integration test")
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

// freshAccount returns an account for a unique user so tests never
// collide on shared rows.
func freshAccount(t *testing.T, r *Repository) savings.Account {
	t.Helper()
	a, err := r.EnsureAccount(context.Background(), "user-"+uuid.NewString(), "EUR")
	if err != nil {
		t.Fatalf("EnsureAccount() error = %v", err)
	}
	return a
}

// settle finishes a move as settled, failing the test on any error.
func settle(t *testing.T, r *Repository, m savings.Move) savings.Account {
	t.Helper()
	a, err := r.FinishMove(context.Background(), m.ID, true, "")
	if err != nil {
		t.Fatalf("FinishMove(%s) error = %v", m.ID, err)
	}
	return a
}

func move(a savings.Account, key string, kind savings.MoveKind, minor int64) savings.Move {
	return savings.Move{
		ID: uuid.NewString(), AccountID: a.ID, IdempotencyKey: key, Kind: kind,
		Amount: savings.Money{AmountMinorUnits: minor, Currency: "EUR"}, Status: savings.MovePending,
	}
}

func TestEnsureAccount_IsIdempotent(t *testing.T) {
	r := NewRepository(testPool(t))
	user := "user-" + uuid.NewString()
	a1, _ := r.EnsureAccount(context.Background(), user, "EUR")
	a2, _ := r.EnsureAccount(context.Background(), user, "EUR")
	if a1.ID != a2.ID {
		t.Fatalf("ids differ: %s vs %s", a1.ID, a2.ID)
	}
	if _, found, _ := r.FindAccount(context.Background(), "nobody-"+uuid.NewString(), "EUR"); found {
		t.Fatal("FindAccount found a user that was never created")
	}
}

func TestDeposit_BalanceOnlyChangesWhenSettled(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)

	m, created, err := r.BeginMove(ctx, move(a, "k1", savings.MoveDeposit, 5000))
	if err != nil || !created {
		t.Fatalf("BeginMove() = created %v, %v", created, err)
	}
	if got, _, _ := r.FindAccount(ctx, a.UserID, "EUR"); got.Balance != 0 {
		t.Fatalf("balance while pending = %d, want 0", got.Balance)
	}
	got, err := r.FinishMove(ctx, m.ID, true, "")
	if err != nil || got.Balance != 5000 {
		t.Fatalf("FinishMove() = %+v, %v; want balance 5000", got, err)
	}
	// Finishing again must not apply the deposit twice.
	got, _ = r.FinishMove(ctx, m.ID, true, "")
	if got.Balance != 5000 {
		t.Fatalf("second FinishMove balance = %d, want 5000", got.Balance)
	}
}

func TestBeginMove_RepeatedKeyReturnsOriginal(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)

	first, _, _ := r.BeginMove(ctx, move(a, "same", savings.MoveDeposit, 100))
	second, created, err := r.BeginMove(ctx, move(a, "same", savings.MoveDeposit, 100))
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("repeat = %+v created %v err %v; want the original move", second, created, err)
	}
	if _, _, err := r.BeginMove(ctx, move(a, "same", savings.MoveDeposit, 999)); !errors.Is(err, savings.ErrKeyReusedWithChanges) {
		t.Fatalf("changed amount error = %v, want ErrKeyReusedWithChanges", err)
	}
}

func TestWithdraw_ReservesAndReleases(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)
	dep, _, _ := r.BeginMove(ctx, move(a, "d", savings.MoveDeposit, 10000))
	settle(t, r, dep)

	w, _, err := r.BeginMove(ctx, move(a, "w", savings.MoveWithdraw, 4000))
	if err != nil {
		t.Fatalf("BeginMove(withdraw) error = %v", err)
	}
	if got, _, _ := r.FindAccount(ctx, a.UserID, "EUR"); got.Balance != 6000 {
		t.Fatalf("balance with reservation = %d, want 6000", got.Balance)
	}
	got, _ := r.FinishMove(ctx, w.ID, false, savings.ReasonPartnerDown)
	if got.Balance != 10000 {
		t.Fatalf("balance after failed withdrawal = %d, want 10000 (released)", got.Balance)
	}
}

func TestWithdraw_InsufficientFunds(t *testing.T) {
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)
	if _, _, err := r.BeginMove(context.Background(), move(a, "w", savings.MoveWithdraw, 1)); !errors.Is(err, savings.ErrInsufficientFunds) {
		t.Fatalf("error = %v, want ErrInsufficientFunds", err)
	}
}

// Ten simultaneous 3,000 withdrawals against 10,000: exactly three can
// be covered. This is the race the FOR UPDATE lock exists to prevent.
func TestWithdraw_ConcurrentNeverOverdraws(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)
	dep, _, _ := r.BeginMove(ctx, move(a, "d", savings.MoveDeposit, 10000))
	settle(t, r, dep)

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, err := r.BeginMove(ctx, move(a, fmt.Sprintf("w%d", i), savings.MoveWithdraw, 3000))
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if ok != 3 {
		t.Fatalf("%d withdrawals succeeded, want exactly 3", ok)
	}
	if got, _, _ := r.FindAccount(ctx, a.UserID, "EUR"); got.Balance != 1000 {
		t.Fatalf("balance = %d, want 1000", got.Balance)
	}
}

func TestApplyCredit_OncePerDay(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)
	dep, _, _ := r.BeginMove(ctx, move(a, "d", savings.MoveDeposit, 100000))
	settle(t, r, dep)

	applied, err := r.ApplyCredit(ctx, a.ID, "2026-10-29", 8, 300)
	if err != nil || !applied {
		t.Fatalf("ApplyCredit() = %v, %v; want applied", applied, err)
	}
	applied, _ = r.ApplyCredit(ctx, a.ID, "2026-10-29", 8, 300)
	if applied {
		t.Fatal("same-day credit applied twice")
	}
	if got, _, _ := r.FindAccount(ctx, a.UserID, "EUR"); got.Balance != 100008 {
		t.Fatalf("balance = %d, want 100008", got.Balance)
	}

	if _, err := r.ApplyCredit(ctx, a.ID, "2026-10-30", 9, 300); err != nil {
		t.Fatal(err)
	}
	credits, _ := r.RecentCredits(ctx, a.ID, 10)
	if len(credits) != 2 || credits[0].Date != "2026-10-30" {
		t.Fatalf("RecentCredits() = %+v, want newest first", credits)
	}
	earned, _ := r.EarnedSince(ctx, a.ID, "2026-10-30")
	if earned != 9 {
		t.Fatalf("EarnedSince(2026-10-30) = %d, want 9", earned)
	}
}

func TestAccrualCandidates_OnlyFundedAndEnabled(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	funded, empty, off := freshAccount(t, r), freshAccount(t, r), freshAccount(t, r)
	for _, a := range []savings.Account{funded, off} {
		m, _, _ := r.BeginMove(ctx, move(a, "d", savings.MoveDeposit, 1000))
		settle(t, r, m)
	}
	if err := r.SetYieldEnabled(ctx, off.ID, false); err != nil {
		t.Fatal(err)
	}

	cands, err := r.AccrualCandidates(ctx, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range cands {
		seen[c.ID] = true
	}
	if !seen[funded.ID] || seen[empty.ID] || seen[off.ID] {
		t.Fatalf("candidates funded=%v empty=%v off=%v, want true/false/false", seen[funded.ID], seen[empty.ID], seen[off.ID])
	}
}

func TestPendingMoves_ListsOnlyOldPendingWithOwner(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	a := freshAccount(t, r)

	stuck, _, _ := r.BeginMove(ctx, move(a, "stuck", savings.MoveDeposit, 700))
	done, _, _ := r.BeginMove(ctx, move(a, "done", savings.MoveDeposit, 800))
	settle(t, r, done)

	future := time.Now().Add(time.Minute)
	pending, err := r.PendingMoves(ctx, future, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var found *savings.PendingMove
	for i := range pending {
		if pending[i].ID == done.ID {
			t.Fatal("a settled move was listed as pending")
		}
		if pending[i].ID == stuck.ID {
			found = &pending[i]
		}
	}
	if found == nil || found.UserID != a.UserID || found.Amount.AmountMinorUnits != 700 {
		t.Fatalf("stuck move = %+v, want it listed with owner %s", found, a.UserID)
	}

	// A move younger than the cutoff is left alone (it may still be in flight).
	recent, _ := r.PendingMoves(ctx, time.Now().Add(-time.Hour), 1000)
	for _, p := range recent {
		if p.ID == stuck.ID {
			t.Fatal("a just-created move was listed despite the age cutoff")
		}
	}
}

func TestTotalBalance_SumsAccountsInCurrency(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(testPool(t))
	before, err := r.TotalBalance(ctx, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	a := freshAccount(t, r)
	m, _, _ := r.BeginMove(ctx, move(a, "d", savings.MoveDeposit, 1234))
	settle(t, r, m)

	after, _ := r.TotalBalance(ctx, "EUR")
	if after-before != 1234 {
		t.Fatalf("total grew by %d, want 1234", after-before)
	}
}

// The balance is derived from immutable facts, and Postgres itself
// (migration 0002) refuses both to rewrite those facts and to record a
// withdrawal the balance cannot cover.
func TestMoneyFacts_AreAppendOnlyAndWithdrawalsAreCoveredInTheDatabase(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	r := NewRepository(pool)
	a := freshAccount(t, r)

	dep, _, err := r.BeginMove(ctx, move(a, "dep", savings.MoveDeposit, 1000))
	if err != nil {
		t.Fatalf("BeginMove() error = %v", err)
	}
	settle(t, r, dep)
	if applied, err := r.ApplyCredit(ctx, a.ID, "2026-01-01", 5, 400); err != nil || !applied {
		t.Fatalf("ApplyCredit() = %v, %v", applied, err)
	}

	for name, stmt := range map[string]string{
		"UPDATE savings_moves":           `UPDATE savings_moves SET amount_minor_units = 1 WHERE account_id = '` + a.ID + `'`,
		"DELETE savings_moves":           `DELETE FROM savings_moves WHERE account_id = '` + a.ID + `'`,
		"UPDATE savings_move_outcomes":   `UPDATE savings_move_outcomes SET status = 'failed' WHERE move_id = '` + dep.ID + `'`,
		"DELETE savings_move_outcomes":   `DELETE FROM savings_move_outcomes WHERE move_id = '` + dep.ID + `'`,
		"UPDATE yield_credits":           `UPDATE yield_credits SET amount_minor_units = 999 WHERE account_id = '` + a.ID + `'`,
		"DELETE yield_credits":           `DELETE FROM yield_credits WHERE account_id = '` + a.ID + `'`,
		"TRUNCATE savings_move_outcomes": `TRUNCATE savings_move_outcomes`,
		// Bypasses the repository's own funds check entirely.
		"overdrawing INSERT": `INSERT INTO savings_moves (id, account_id, idempotency_key, kind, amount_minor_units, currency)
			VALUES ('` + uuid.NewString() + `', '` + a.ID + `', 'raw', 'withdraw', 1006, 'EUR')`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("%s succeeded, want it rejected by the database", name)
		}
	}

	got, _, err := r.FindAccount(ctx, a.UserID, "EUR")
	if err != nil || got.Balance != 1005 {
		t.Fatalf("balance after rejected statements = %d, %v; want 1005", got.Balance, err)
	}
}
