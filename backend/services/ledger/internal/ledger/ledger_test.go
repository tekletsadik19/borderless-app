package ledger

import (
	"context"
	"errors"
	"testing"
)

// fakeRepository is an in-memory Repository used to unit-test Ledger's
// validation logic without a database — the Postgres-backed
// implementation is exercised separately by
// internal/postgres's integration tests.
type fakeRepository struct {
	accounts map[string]Account
	entries  []Entry
	postErr  error
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{accounts: make(map[string]Account)}
}

func (f *fakeRepository) CreateAccount(_ context.Context, account Account) error {
	f.accounts[account.ID] = account
	return nil
}

func (f *fakeRepository) EnsureAccount(_ context.Context, account Account) (string, error) {
	for id, a := range f.accounts {
		if a.OwnerType == account.OwnerType && a.OwnerID == account.OwnerID && a.Currency == account.Currency && a.AccountType == account.AccountType {
			return id, nil
		}
	}
	f.accounts[account.ID] = account
	return account.ID, nil
}

func (f *fakeRepository) PostEntries(_ context.Context, entries []Entry) error {
	if f.postErr != nil {
		return f.postErr
	}

	seen := make(map[[2]string]bool)
	for _, e := range f.entries {
		seen[[2]string{e.IdempotencyKey, e.AccountID}] = true
	}

	for _, e := range entries {
		key := [2]string{e.IdempotencyKey, e.AccountID}
		if seen[key] {
			continue // matches the real repository's ON CONFLICT DO NOTHING behavior
		}
		f.entries = append(f.entries, e)
		seen[key] = true
	}

	return nil
}

func (f *fakeRepository) ListBalances(_ context.Context, ownerType OwnerType, ownerID string, accountType AccountType) ([]AccountBalance, error) {
	byCurrency := map[string]int64{}
	for id, a := range f.accounts {
		if a.OwnerType != ownerType || a.OwnerID != ownerID || a.AccountType != accountType {
			continue
		}
		byCurrency[a.Currency] += 0
		for _, e := range f.entries {
			if e.AccountID != id {
				continue
			}
			if e.Direction == Credit {
				byCurrency[a.Currency] += e.AmountMinorUnits
			} else {
				byCurrency[a.Currency] -= e.AmountMinorUnits
			}
		}
	}
	var out []AccountBalance
	for _, c := range []string{"EUR", "SEK", "USD"} { // fixed order: the fake only needs a few
		if v, ok := byCurrency[c]; ok {
			out = append(out, AccountBalance{Currency: c, BalanceMinorUnits: v})
		}
	}
	return out, nil
}

func balancedEURPair(t *testing.T, txID string, amount int64, idemKey string) []Entry {
	t.Helper()
	return []Entry{
		{ID: "e1", TransactionID: txID, AccountID: "sender-wallet", AmountMinorUnits: amount, Currency: "EUR", Direction: Debit, IdempotencyKey: idemKey + "-debit"},
		{ID: "e2", TransactionID: txID, AccountID: "settlement", AmountMinorUnits: amount, Currency: "EUR", Direction: Credit, IdempotencyKey: idemKey + "-credit"},
	}
}

func TestPost_BalancedTransaction_Succeeds(t *testing.T) {
	repo := newFakeRepository()
	l := New(repo)

	entries := balancedEURPair(t, "tx-1", 20000, "idem-1")
	if err := l.Post(context.Background(), entries); err != nil {
		t.Fatalf("Post() error = %v, want nil", err)
	}
	if len(repo.entries) != 2 {
		t.Fatalf("expected 2 entries persisted, got %d", len(repo.entries))
	}
}

func TestPost_UnbalancedTransaction_Rejected(t *testing.T) {
	repo := newFakeRepository()
	l := New(repo)

	entries := []Entry{
		{ID: "e1", TransactionID: "tx-2", AccountID: "sender-wallet", AmountMinorUnits: 20000, Currency: "EUR", Direction: Debit, IdempotencyKey: "idem-2-debit"},
		{ID: "e2", TransactionID: "tx-2", AccountID: "settlement", AmountMinorUnits: 19999, Currency: "EUR", Direction: Credit, IdempotencyKey: "idem-2-credit"},
	}

	err := l.Post(context.Background(), entries)
	if !errors.Is(err, ErrUnbalancedTransaction) {
		t.Fatalf("Post() error = %v, want ErrUnbalancedTransaction", err)
	}
	if len(repo.entries) != 0 {
		t.Fatalf("expected no entries persisted on validation failure, got %d", len(repo.entries))
	}
}

func TestPost_MixedCurrenciesEachMustBalance(t *testing.T) {
	repo := newFakeRepository()
	l := New(repo)

	// EUR leg balances, ETB leg does not -> whole transaction rejected.
	entries := []Entry{
		{ID: "e1", TransactionID: "tx-3", AccountID: "sender-wallet", AmountMinorUnits: 20000, Currency: "EUR", Direction: Debit, IdempotencyKey: "idem-3-a"},
		{ID: "e2", TransactionID: "tx-3", AccountID: "settlement-eur", AmountMinorUnits: 20000, Currency: "EUR", Direction: Credit, IdempotencyKey: "idem-3-b"},
		{ID: "e3", TransactionID: "tx-3", AccountID: "settlement-etb", AmountMinorUnits: 250000, Currency: "ETB", Direction: Debit, IdempotencyKey: "idem-3-c"},
		{ID: "e4", TransactionID: "tx-3", AccountID: "recipient-wallet", AmountMinorUnits: 249000, Currency: "ETB", Direction: Credit, IdempotencyKey: "idem-3-d"},
	}

	if err := l.Post(context.Background(), entries); !errors.Is(err, ErrUnbalancedTransaction) {
		t.Fatalf("Post() error = %v, want ErrUnbalancedTransaction", err)
	}
}

func TestPost_NoEntries_Rejected(t *testing.T) {
	l := New(newFakeRepository())
	if err := l.Post(context.Background(), nil); !errors.Is(err, ErrNoEntries) {
		t.Fatalf("Post() error = %v, want ErrNoEntries", err)
	}
}

func TestPost_NonPositiveAmount_Rejected(t *testing.T) {
	l := New(newFakeRepository())
	entries := []Entry{
		{ID: "e1", TransactionID: "tx-4", AccountID: "a", AmountMinorUnits: 0, Currency: "EUR", Direction: Debit, IdempotencyKey: "idem-4"},
	}
	if err := l.Post(context.Background(), entries); !errors.Is(err, ErrUnbalancedTransaction) {
		t.Fatalf("Post() error = %v, want ErrUnbalancedTransaction (non-positive amount)", err)
	}
}

func TestPost_MissingIdempotencyKey_Rejected(t *testing.T) {
	l := New(newFakeRepository())
	entries := []Entry{
		{ID: "e-keyless", TransactionID: "tx-keyless", AccountID: "a", AmountMinorUnits: 1, Currency: "EUR", Direction: Debit},
		{ID: "e-keyless-offset", TransactionID: "tx-keyless", AccountID: "b", AmountMinorUnits: 1, Currency: "EUR", Direction: Credit, IdempotencyKey: "offset"},
	}
	if err := l.Post(context.Background(), entries); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("Post() error = %v, want ErrInvalidEntry for missing idempotency key", err)
	}
}

func TestPost_WhitespaceIdempotencyKey_Rejected(t *testing.T) {
	l := New(newFakeRepository())
	entries := []Entry{
		{ID: "e-whitespace", TransactionID: "tx-whitespace", AccountID: "a", AmountMinorUnits: 1, Currency: "EUR", Direction: Debit, IdempotencyKey: " \t"},
		{ID: "e-whitespace-offset", TransactionID: "tx-whitespace", AccountID: "b", AmountMinorUnits: 1, Currency: "EUR", Direction: Credit, IdempotencyKey: "offset"},
	}
	if err := l.Post(context.Background(), entries); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("Post() error = %v, want ErrInvalidEntry for whitespace idempotency key", err)
	}
}

// TestPost_RetriedIdempotencyKey_IsNoOp exercises the same
// no-duplicate-posting contract the Postgres repository provides via
// its UNIQUE(idempotency_key, account_id) constraint — here against
// the fake, to document and lock in the expected behavior at the
// Ledger API level.
func TestPost_RetriedIdempotencyKey_IsNoOp(t *testing.T) {
	repo := newFakeRepository()
	l := New(repo)

	entries := balancedEURPair(t, "tx-5", 5000, "idem-5")

	if err := l.Post(context.Background(), entries); err != nil {
		t.Fatalf("first Post() error = %v", err)
	}
	if err := l.Post(context.Background(), entries); err != nil {
		t.Fatalf("retried Post() error = %v, want nil (idempotent no-op)", err)
	}

	if len(repo.entries) != 2 {
		t.Fatalf("expected exactly 2 entries persisted after a retried post, got %d", len(repo.entries))
	}
}

func TestPost_RepositoryError_Propagated(t *testing.T) {
	repo := newFakeRepository()
	repo.postErr = errors.New("connection reset")
	l := New(repo)

	entries := balancedEURPair(t, "tx-6", 100, "idem-6")
	err := l.Post(context.Background(), entries)
	if err == nil {
		t.Fatal("Post() error = nil, want wrapped repository error")
	}
}

func TestEnsureAccount_ReturnsExistingForSameIdentity(t *testing.T) {
	l := New(newFakeRepository())
	acct := Account{ID: "a1", OwnerType: OwnerTypeInternal, OwnerID: "o1", Currency: "EUR", AccountType: AccountTypeSettlement}

	first, err := l.EnsureAccount(context.Background(), acct)
	if err != nil {
		t.Fatalf("EnsureAccount() error = %v", err)
	}
	acct.ID = "a2" // a retry generates a fresh candidate ID
	second, err := l.EnsureAccount(context.Background(), acct)
	if err != nil {
		t.Fatalf("EnsureAccount() error = %v", err)
	}
	if first != second {
		t.Fatalf("EnsureAccount() returned %q then %q for the same identity, want the same account", first, second)
	}
}

func TestPost_RequireSufficientFundsOnCredit_Rejected(t *testing.T) {
	repo := newFakeRepository()
	l := New(repo)

	entries := balancedEURPair(t, "tx-1", 100, "idem-1")
	entries[1].RequireSufficientFunds = true // the credit leg

	if err := l.Post(context.Background(), entries); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("Post() error = %v, want ErrInvalidEntry", err)
	}
	if len(repo.entries) != 0 {
		t.Fatalf("persisted %d entries for an invalid posting, want 0", len(repo.entries))
	}
}

func TestListBalances_SumsCreditsMinusDebitsPerCurrency(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepository()
	l := New(repo)
	const owner = "11111111-1111-1111-1111-111111111111"
	wallet, _ := l.EnsureAccount(ctx, Account{ID: "w-eur", OwnerType: OwnerTypeUser, OwnerID: owner, Currency: "EUR", AccountType: AccountTypeWallet})
	_, _ = l.EnsureAccount(ctx, Account{ID: "w-sek", OwnerType: OwnerTypeUser, OwnerID: owner, Currency: "SEK", AccountType: AccountTypeWallet})
	src, _ := l.EnsureAccount(ctx, Account{ID: "src", OwnerType: OwnerTypeInternal, OwnerID: "22222222-2222-2222-2222-222222222222", Currency: "EUR", AccountType: AccountTypeSettlement})

	post := func(key string, from, to string, amount int64) {
		t.Helper()
		err := l.Post(ctx, []Entry{
			{ID: key + "-d", TransactionID: key, AccountID: from, AmountMinorUnits: amount, Currency: "EUR", Direction: Debit, IdempotencyKey: key + "-d"},
			{ID: key + "-c", TransactionID: key, AccountID: to, AmountMinorUnits: amount, Currency: "EUR", Direction: Credit, IdempotencyKey: key + "-c"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	post("fund", src, wallet, 10_000)
	post("spend", wallet, src, 2_500)

	got, err := l.ListBalances(ctx, OwnerTypeUser, owner, AccountTypeWallet)
	if err != nil {
		t.Fatal(err)
	}
	want := []AccountBalance{{"EUR", 7_500}, {"SEK", 0}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ListBalances() = %v, want %v", got, want)
	}

	none, err := l.ListBalances(ctx, OwnerTypeUser, "33333333-3333-3333-3333-333333333333", AccountTypeWallet)
	if err != nil || len(none) != 0 {
		t.Fatalf("an owner with no accounts should get an empty list, got %v, %v", none, err)
	}
}
