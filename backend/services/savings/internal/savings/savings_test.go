package savings

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// --- fakes -----------------------------------------------------------

type memRepo struct {
	accounts map[string]*Account // by id
	moves    map[string]*Move    // by id
	keys     map[string]string   // account|key -> move id
	credits  map[string]int64    // account|date -> amount
}

func newMemRepo() *memRepo {
	return &memRepo{accounts: map[string]*Account{}, moves: map[string]*Move{}, keys: map[string]string{}, credits: map[string]int64{}}
}

func (r *memRepo) find(userID, currency string) *Account {
	for _, a := range r.accounts {
		if a.UserID == userID && a.Currency == currency {
			return a
		}
	}
	return nil
}

func (r *memRepo) EnsureAccount(_ context.Context, userID, currency string) (Account, error) {
	if a := r.find(userID, currency); a != nil {
		return *a, nil
	}
	a := &Account{ID: fmt.Sprintf("acct-%d", len(r.accounts)+1), UserID: userID, Currency: currency, YieldEnabled: true}
	r.accounts[a.ID] = a
	return *a, nil
}

func (r *memRepo) FindAccount(_ context.Context, userID, currency string) (Account, bool, error) {
	if a := r.find(userID, currency); a != nil {
		return *a, true, nil
	}
	return Account{}, false, nil
}

func (r *memRepo) BeginMove(_ context.Context, m Move) (Move, bool, error) {
	if id, ok := r.keys[m.AccountID+"|"+m.IdempotencyKey]; ok {
		stored := r.moves[id]
		if stored.Kind != m.Kind || stored.Amount != m.Amount {
			return Move{}, false, ErrKeyReusedWithChanges
		}
		return *stored, false, nil
	}
	a := r.accounts[m.AccountID]
	if m.Kind == MoveWithdraw {
		if a.Balance < m.Amount.AmountMinorUnits {
			return Move{}, false, ErrInsufficientFunds
		}
		a.Balance -= m.Amount.AmountMinorUnits
	}
	cp := m
	r.moves[m.ID] = &cp
	r.keys[m.AccountID+"|"+m.IdempotencyKey] = m.ID
	return m, true, nil
}

func (r *memRepo) FinishMove(_ context.Context, moveID string, settled bool, reason string) (Account, error) {
	m := r.moves[moveID]
	a := r.accounts[m.AccountID]
	if m.Status != MovePending {
		return *a, nil
	}
	switch {
	case settled:
		m.Status = MoveSettled
		if m.Kind == MoveDeposit {
			a.Balance += m.Amount.AmountMinorUnits
		}
	default:
		m.Status, m.FailureReason = MoveFailed, reason
		if m.Kind == MoveWithdraw {
			a.Balance += m.Amount.AmountMinorUnits
		}
	}
	return *a, nil
}

func (r *memRepo) SetYieldEnabled(_ context.Context, id string, enabled bool) error {
	r.accounts[id].YieldEnabled = enabled
	return nil
}

func (r *memRepo) ApplyCredit(_ context.Context, id, date string, amount int64, _ int32) (bool, error) {
	k := id + "|" + date
	if _, ok := r.credits[k]; ok {
		return false, nil
	}
	r.credits[k] = amount
	r.accounts[id].Balance += amount
	return true, nil
}

func (r *memRepo) RecentCredits(_ context.Context, id string, _ int) ([]Credit, error) {
	var out []Credit
	for k, v := range r.credits {
		if len(k) > len(id) && k[:len(id)] == id {
			out = append(out, Credit{Date: k[len(id)+1:], Amount: v})
		}
	}
	return out, nil
}

func (r *memRepo) EarnedSince(_ context.Context, id, from string) (int64, error) {
	var sum int64
	for k, v := range r.credits {
		if len(k) > len(id) && k[:len(id)] == id && k[len(id)+1:] >= from {
			sum += v
		}
	}
	return sum, nil
}

func (r *memRepo) PendingMoves(_ context.Context, _ time.Time, _ int) ([]PendingMove, error) {
	var out []PendingMove
	for _, m := range r.moves {
		if m.Status == MovePending {
			out = append(out, PendingMove{Move: *m, UserID: r.accounts[m.AccountID].UserID})
		}
	}
	return out, nil
}

func (r *memRepo) TotalBalance(_ context.Context, currency string) (int64, error) {
	var sum int64
	for _, a := range r.accounts {
		if a.Currency == currency {
			sum += a.Balance
		}
	}
	return sum, nil
}

func (r *memRepo) AccrualCandidates(_ context.Context, currency string) ([]Account, error) {
	var out []Account
	for _, a := range r.accounts {
		if a.Currency == currency && a.Balance > 0 && a.YieldEnabled {
			out = append(out, *a)
		}
	}
	return out, nil
}

// fakeLedger enforces the real ledger's contract: each posting must
// balance, and a (key, account) pair applies at most once.
type fakeLedger struct {
	seen     map[string]bool
	net      map[string]int64 // ledger account -> credits minus debits
	posts    int
	failPost error
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{seen: map[string]bool{}, net: map[string]int64{}}
}

func (l *fakeLedger) EnsureAccount(_ context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	return ownerType + "/" + ownerID + "/" + currency + "/" + accountType, nil
}

func (l *fakeLedger) Post(_ context.Context, _ string, entries []LedgerEntry) error {
	if l.failPost != nil {
		return l.failPost
	}
	var sum int64
	for _, e := range entries {
		if e.Debit {
			sum -= e.Amount.AmountMinorUnits
		} else {
			sum += e.Amount.AmountMinorUnits
		}
	}
	if sum != 0 {
		return fmt.Errorf("unbalanced posting: %d", sum)
	}
	for _, e := range entries {
		// Mirror the real ledger: a guarded debit is refused when the
		// account lacks funds, unless that exact entry already posted.
		if e.Debit && e.RequireSufficientFunds && !l.seen[e.IdempotencyKey+"|"+e.AccountID] &&
			l.net[e.AccountID] < e.Amount.AmountMinorUnits {
			return ErrLedgerInsufficientFunds
		}
	}
	l.posts++
	for _, e := range entries {
		k := e.IdempotencyKey + "|" + e.AccountID
		if l.seen[k] {
			continue
		}
		l.seen[k] = true
		if e.Debit {
			l.net[e.AccountID] -= e.Amount.AmountMinorUnits
		} else {
			l.net[e.AccountID] += e.Amount.AmountMinorUnits
		}
	}
	return nil
}

type fakeYield struct {
	deposits, redeems int
	depositResult     YieldResult
	redeemResult      YieldResult
	depositErr        error
	rate              Rate
	rateErr           error
	held              int64 // what the partner reports holding
}

func newFakeYield() *fakeYield {
	return &fakeYield{depositResult: YieldResult{Settled: true}, redeemResult: YieldResult{Settled: true}, rate: Rate{AnnualBasisPoints: 365, AsOfUnix: 1}}
}

func (y *fakeYield) Deposit(context.Context, string, Money) (YieldResult, error) {
	y.deposits++
	return y.depositResult, y.depositErr
}

func (y *fakeYield) Redeem(context.Context, string, Money) (YieldResult, error) {
	y.redeems++
	return y.redeemResult, nil
}

func (y *fakeYield) Rate(context.Context, string) (Rate, error) { return y.rate, y.rateErr }

func (y *fakeYield) Balance(context.Context, string) (int64, error) { return y.held, nil }

type fakeScreener struct{ blocked bool }

func (s fakeScreener) Screen(context.Context, string, string, Money) (bool, error) {
	return s.blocked, nil
}

type harness struct {
	svc    *Service
	repo   *memRepo
	ledger *fakeLedger
	yield  *fakeYield
}

func newHarness(screener Screener) *harness {
	h := &harness{repo: newMemRepo(), ledger: newFakeLedger(), yield: newFakeYield()}
	if screener == nil {
		screener = fakeScreener{}
	}
	fixed := func() time.Time { return time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC) }
	h.svc = New(h.repo, h.ledger, h.yield, screener, Config{PartnerID: "sim_yield", Currencies: []string{"EUR"}}, fixed)
	return h
}

func eur(minor int64) Money { return Money{AmountMinorUnits: minor, Currency: "EUR"} }

// mustDeposit seeds a settled deposit, failing the test on any error.
func (h *harness) mustDeposit(t *testing.T, user, key string, amount Money) {
	t.Helper()
	res, err := h.svc.Deposit(context.Background(), user, key, amount)
	if err != nil || res.Status != MoveSettled {
		t.Fatalf("seed Deposit(%s, %s) = %+v, %v; want settled", user, key, res, err)
	}
}

func (h *harness) savingsLedgerNet() int64 {
	var sum int64
	for id, n := range h.ledger.net {
		if len(id) >= 7 && id[len(id)-7:] == "savings" {
			sum += n
		}
	}
	return sum
}

// --- deposits --------------------------------------------------------

func TestDeposit_HappyPath(t *testing.T) {
	h := newHarness(nil)
	res, err := h.svc.Deposit(context.Background(), "u1", "k1", eur(20000))
	if err != nil || res.Status != MoveSettled || res.Balance.AmountMinorUnits != 20000 {
		t.Fatalf("Deposit() = %+v, %v; want settled with balance 20000", res, err)
	}
	if h.yield.deposits != 1 {
		t.Fatalf("yield deposits = %d, want 1", h.yield.deposits)
	}
	if got := h.savingsLedgerNet(); got != 20000 {
		t.Fatalf("savings ledger net = %d, want 20000", got)
	}
}

func TestDeposit_RetrySameKey_MovesOnce(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "k1", eur(5000))
	res, err := h.svc.Deposit(ctx, "u1", "k1", eur(5000))
	if err != nil || res.Status != MoveSettled || res.Balance.AmountMinorUnits != 5000 {
		t.Fatalf("retry = %+v, %v; want the stored settled result", res, err)
	}
	if h.yield.deposits != 1 || h.ledger.posts != 1 {
		t.Fatalf("deposits=%d posts=%d, want 1 and 1 (no second movement)", h.yield.deposits, h.ledger.posts)
	}
}

func TestDeposit_KeyReusedWithDifferentAmount_Rejected(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "k1", eur(5000))
	if _, err := h.svc.Deposit(ctx, "u1", "k1", eur(9999)); !errors.Is(err, ErrKeyReusedWithChanges) {
		t.Fatalf("error = %v, want ErrKeyReusedWithChanges", err)
	}
}

func TestDeposit_PartnerDeclines_UndoesLedgerAndLeavesBalance(t *testing.T) {
	h := newHarness(nil)
	h.yield.depositResult = YieldResult{Settled: false, FailureReason: ReasonDeclined}
	res, err := h.svc.Deposit(context.Background(), "u1", "k1", eur(7000))
	if err != nil || res.Status != MoveFailed || res.FailureReason != ReasonDeclined || res.Balance.AmountMinorUnits != 0 {
		t.Fatalf("Deposit() = %+v, %v; want failed/DECLINED, balance 0", res, err)
	}
	if got := h.savingsLedgerNet(); got != 0 {
		t.Fatalf("savings ledger net = %d, want 0 after the undo posting", got)
	}
}

func TestDeposit_PartnerUnreachable_MapsReason(t *testing.T) {
	h := newHarness(nil)
	h.yield.depositResult = YieldResult{Settled: false, FailureReason: "PARTNER_UNREACHABLE"}
	res, _ := h.svc.Deposit(context.Background(), "u1", "k1", eur(100))
	if res.FailureReason != ReasonPartnerDown {
		t.Fatalf("FailureReason = %q, want %q", res.FailureReason, ReasonPartnerDown)
	}
}

func TestDeposit_Blocked_MovesNothing(t *testing.T) {
	h := newHarness(fakeScreener{blocked: true})
	res, err := h.svc.Deposit(context.Background(), "u1", "k1", eur(100))
	if err != nil || res.Status != MoveFailed || res.FailureReason != ReasonAccountFrozen {
		t.Fatalf("Deposit() = %+v, %v; want failed/ACCOUNT_FROZEN", res, err)
	}
	if h.yield.deposits != 0 || h.ledger.posts != 0 {
		t.Fatalf("deposits=%d posts=%d, want nothing to move", h.yield.deposits, h.ledger.posts)
	}
}

func TestDeposit_InfraFailure_StaysPendingThenResumesWithoutDoubleBooking(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.yield.depositErr = errors.New("network")
	if _, err := h.svc.Deposit(ctx, "u1", "k1", eur(3000)); err == nil {
		t.Fatal("Deposit() error = nil, want the infrastructure error")
	}
	if got := h.repo.find("u1", "EUR").Balance; got != 0 {
		t.Fatalf("balance while pending = %d, want 0", got)
	}

	h.yield.depositErr = nil
	res, err := h.svc.Deposit(ctx, "u1", "k1", eur(3000))
	if err != nil || res.Status != MoveSettled || res.Balance.AmountMinorUnits != 3000 {
		t.Fatalf("resume = %+v, %v; want settled 3000", res, err)
	}
	if got := h.savingsLedgerNet(); got != 3000 {
		t.Fatalf("savings ledger net = %d, want 3000 (booked once despite two posts)", got)
	}
}

func TestMove_Validation(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	if _, err := h.svc.Deposit(ctx, "u1", "", eur(100)); !errors.Is(err, ErrMissingKey) {
		t.Errorf("empty key: %v", err)
	}
	if _, err := h.svc.Deposit(ctx, "u1", "k", eur(0)); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("zero amount: %v", err)
	}
	if _, err := h.svc.Deposit(ctx, "u1", "k", eur(-5)); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("negative amount: %v", err)
	}
	if _, err := h.svc.Deposit(ctx, "u1", "k", Money{AmountMinorUnits: 5, Currency: "ETB"}); !errors.Is(err, ErrUnsupportedCurrency) {
		t.Errorf("ETB: %v", err)
	}
}

// --- withdrawals -----------------------------------------------------

func TestWithdraw_HappyPath(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(10000))
	res, err := h.svc.Withdraw(ctx, "u1", "w", eur(4000))
	if err != nil || res.Status != MoveSettled || res.Balance.AmountMinorUnits != 6000 {
		t.Fatalf("Withdraw() = %+v, %v; want settled with balance 6000", res, err)
	}
	if got := h.savingsLedgerNet(); got != 6000 {
		t.Fatalf("savings ledger net = %d, want 6000", got)
	}
}

func TestWithdraw_MoreThanBalance_FailsWithoutCallingPartner(t *testing.T) {
	h := newHarness(nil)
	res, err := h.svc.Withdraw(context.Background(), "u1", "w", eur(100))
	if err != nil || res.Status != MoveFailed || res.FailureReason != ReasonInsufficientFunds {
		t.Fatalf("Withdraw() = %+v, %v; want failed/INSUFFICIENT_FUNDS", res, err)
	}
	if h.yield.redeems != 0 {
		t.Fatal("partner was called for a withdrawal that could not be covered")
	}
}

func TestWithdraw_PartnerFails_ReleasesReservation(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(10000))
	h.yield.redeemResult = YieldResult{Settled: false, FailureReason: "PARTNER_UNREACHABLE"}
	res, err := h.svc.Withdraw(ctx, "u1", "w", eur(4000))
	if err != nil || res.Status != MoveFailed || res.Balance.AmountMinorUnits != 10000 {
		t.Fatalf("Withdraw() = %+v, %v; want failed with the full 10000 restored", res, err)
	}
	if got := h.savingsLedgerNet(); got != 10000 {
		t.Fatalf("savings ledger net = %d, want 10000 (nothing booked)", got)
	}
}

func TestWithdraw_ConcurrentOverdraw_SecondFails(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(10000))
	first, _ := h.svc.Withdraw(ctx, "u1", "w1", eur(7000))
	second, _ := h.svc.Withdraw(ctx, "u1", "w2", eur(7000))
	if first.Status != MoveSettled || second.FailureReason != ReasonInsufficientFunds {
		t.Fatalf("first=%+v second=%+v; want the second to be INSUFFICIENT_FUNDS", first, second)
	}
}

// --- overview --------------------------------------------------------

func TestOverview_NoAccount_ZeroBalanceAndDoesNotCreateOne(t *testing.T) {
	h := newHarness(nil)
	o, err := h.svc.Overview(context.Background(), "new-user", "EUR")
	if err != nil || o.Balance.AmountMinorUnits != 0 || o.Rate.AnnualBasisPoints != 365 {
		t.Fatalf("Overview() = %+v, %v", o, err)
	}
	if len(h.repo.accounts) != 0 {
		t.Fatal("a read created an account")
	}
}

func TestOverview_RateUnavailable_StillReturnsBalance(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(2500))
	h.yield.rateErr = errors.New("down")
	o, err := h.svc.Overview(ctx, "u1", "EUR")
	if err != nil || o.Balance.AmountMinorUnits != 2500 || o.Rate.AsOfUnix != 0 {
		t.Fatalf("Overview() = %+v, %v; want balance with no rate", o, err)
	}
}

// --- accrual ---------------------------------------------------------

func TestDailyYield(t *testing.T) {
	cases := []struct {
		balance int64
		bps     int32
		want    int64
	}{
		{1_000_000, 365, 100}, // 10,000.00 at 3.65%: 1.00/day
		{20000, 300, 1},       // 200.00 at 3.00% earns 1.64 cents, floored to 1
		{100, 300, 0},         // sub-cent floors to zero
		{0, 300, 0},           // empty
		{1000, 0, 0},          // no rate
		{-5, 300, 0},          // never credits a negative balance
		{900_000_000_000_000_000, 300, 73972602739726}, // balance x bps overflows int64 without big ints
	}
	for _, c := range cases {
		if got := DailyYield(c.balance, c.bps, 365); got != c.want {
			t.Errorf("DailyYield(%d, %d) = %d, want %d", c.balance, c.bps, got, c.want)
		}
	}
}

func TestAccrueDay_CreditsOnceAndIsIdempotent(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(1_000_000))
	day := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)

	sum, err := h.svc.AccrueDay(ctx, day)
	if err != nil || sum.Credited != 1 {
		t.Fatalf("AccrueDay() = %+v, %v; want 1 credited", sum, err)
	}
	if got := h.repo.find("u1", "EUR").Balance; got != 1_000_100 {
		t.Fatalf("balance = %d, want 1000100", got)
	}

	sum, _ = h.svc.AccrueDay(ctx, day)
	if sum.Credited != 0 || sum.Skipped != 1 {
		t.Fatalf("second run = %+v, want 0 credited, 1 skipped", sum)
	}
	if got := h.repo.find("u1", "EUR").Balance; got != 1_000_100 {
		t.Fatalf("balance after re-run = %d, want unchanged 1000100", got)
	}
	if got := h.savingsLedgerNet(); got != 1_000_100 {
		t.Fatalf("savings ledger net = %d, want 1000100 (credited once)", got)
	}
}

func TestAccrueDay_SkipsYieldDisabledAndEmpty(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "off", "d", eur(1_000_000))
	if err := h.svc.SetYield(ctx, "off", "EUR", false); err != nil {
		t.Fatal(err)
	}
	h.mustDeposit(t, "tiny", "d", eur(100))

	sum, err := h.svc.AccrueDay(ctx, time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC))
	if err != nil || sum.Credited != 0 {
		t.Fatalf("AccrueDay() = %+v, %v; want nothing credited", sum, err)
	}
}

func TestAccrueDay_LedgerFailure_CountsFailedAndRetries(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(1_000_000))
	day := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)

	h.ledger.failPost = errors.New("ledger down")
	sum, _ := h.svc.AccrueDay(ctx, day)
	if sum.Failed != 1 || sum.Credited != 0 {
		t.Fatalf("AccrueDay() = %+v, want 1 failed", sum)
	}
	if got := h.repo.find("u1", "EUR").Balance; got != 1_000_000 {
		t.Fatalf("balance = %d; a failed ledger post must not credit the balance", got)
	}

	h.ledger.failPost = nil
	sum, _ = h.svc.AccrueDay(ctx, day)
	if sum.Credited != 1 {
		t.Fatalf("retry = %+v, want 1 credited", sum)
	}
}

// --- wallet funds ----------------------------------------------------

func (h *harness) enforceFunds() { h.svc.cfg.EnforceWalletFunds = true }

// fundWallet credits the user's wallet in the fake ledger, as an Add
// Money pay-in would.
func (h *harness) fundWallet(user string, minor int64) {
	h.ledger.net["user/"+deterministicUUID("user:"+user)+"/EUR/wallet"] += minor
}

func TestDeposit_WalletCannotCover_FailsAndMovesNothing(t *testing.T) {
	h := newHarness(nil)
	h.enforceFunds()
	h.fundWallet("u1", 1000)

	res, err := h.svc.Deposit(context.Background(), "u1", "k1", eur(5000))
	if err != nil || res.Status != MoveFailed || res.FailureReason != ReasonInsufficientFunds || res.Balance.AmountMinorUnits != 0 {
		t.Fatalf("Deposit() = %+v, %v; want failed/INSUFFICIENT_FUNDS, balance 0", res, err)
	}
	if h.yield.deposits != 0 {
		t.Fatal("partner was called for a deposit the wallet could not cover")
	}
	if got := h.ledger.net["user/"+deterministicUUID("user:u1")+"/EUR/wallet"]; got != 1000 {
		t.Fatalf("wallet = %d, want untouched 1000", got)
	}
}

func TestDeposit_WalletCovers_Succeeds(t *testing.T) {
	h := newHarness(nil)
	h.enforceFunds()
	h.fundWallet("u1", 5000)
	res, err := h.svc.Deposit(context.Background(), "u1", "k1", eur(5000))
	if err != nil || res.Status != MoveSettled {
		t.Fatalf("Deposit() = %+v, %v; want settled", res, err)
	}
}

func TestDeposit_FundsCheckRetryAfterCrash_IsNotRejected(t *testing.T) {
	h := newHarness(nil)
	h.enforceFunds()
	h.fundWallet("u1", 5000)
	ctx := context.Background()

	// Partner is down: the ledger debit has already emptied the wallet
	// when the move is left PENDING. The retry must not trip the funds
	// check on its own, already-posted debit.
	h.yield.depositErr = errors.New("network")
	if _, err := h.svc.Deposit(ctx, "u1", "k1", eur(5000)); err == nil {
		t.Fatal("want the infrastructure error")
	}
	h.yield.depositErr = nil
	res, err := h.svc.Deposit(ctx, "u1", "k1", eur(5000))
	if err != nil || res.Status != MoveSettled {
		t.Fatalf("retry = %+v, %v; want settled", res, err)
	}
}

func TestWithdraw_IsNeverFundsGuarded(t *testing.T) {
	h := newHarness(nil)
	h.mustDeposit(t, "u1", "d", eur(5000))
	h.enforceFunds() // wallet is empty, but money coming IN to it must not be guarded
	res, err := h.svc.Withdraw(context.Background(), "u1", "w", eur(5000))
	if err != nil || res.Status != MoveSettled {
		t.Fatalf("Withdraw() = %+v, %v; want settled", res, err)
	}
}

// --- recovery and reconciliation --------------------------------------

func TestRecoverPending_ResumesCrashedDeposit(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.yield.depositErr = errors.New("network")
	if _, err := h.svc.Deposit(ctx, "u1", "k1", eur(3000)); err == nil {
		t.Fatal("want the infrastructure error")
	}

	h.yield.depositErr = nil
	sum, err := h.svc.RecoverPending(ctx, time.Minute)
	if err != nil || sum.Resolved != 1 || sum.StillPending != 0 {
		t.Fatalf("RecoverPending() = %+v, %v; want 1 resolved", sum, err)
	}
	if got := h.repo.find("u1", "EUR").Balance; got != 3000 {
		t.Fatalf("balance = %d, want 3000", got)
	}
	if got := h.savingsLedgerNet(); got != 3000 {
		t.Fatalf("savings ledger net = %d, want 3000 (booked once)", got)
	}

	// The caller retrying afterwards sees the settled result, no new movement.
	res, _ := h.svc.Deposit(ctx, "u1", "k1", eur(3000))
	if res.Status != MoveSettled || h.yield.deposits != 2 {
		t.Fatalf("late retry = %+v after %d partner deposits; want settled and no third", res, h.yield.deposits)
	}
}

func TestRecoverPending_StillDown_LeavesPending(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.yield.depositErr = errors.New("network")
	_, _ = h.svc.Deposit(ctx, "u1", "k1", eur(3000)) // the failure is the setup

	sum, _ := h.svc.RecoverPending(ctx, time.Minute)
	if sum.StillPending != 1 || sum.Resolved != 0 {
		t.Fatalf("RecoverPending() = %+v, want 1 still pending", sum)
	}
}

func TestRecoverPending_NothingPending(t *testing.T) {
	h := newHarness(nil)
	sum, err := h.svc.RecoverPending(context.Background(), time.Minute)
	if err != nil || sum != (RecoverSummary{}) {
		t.Fatalf("RecoverPending() = %+v, %v; want zero", sum, err)
	}
}

func TestReconcile_ReportsDrift(t *testing.T) {
	h := newHarness(nil)
	ctx := context.Background()
	h.mustDeposit(t, "u1", "d", eur(10000))

	h.yield.held = 10000
	r, err := h.svc.Reconcile(ctx, "EUR")
	if err != nil || r.Drift != 0 || r.Owed != 10000 {
		t.Fatalf("Reconcile() = %+v, %v; want no drift", r, err)
	}

	h.yield.held = 9990
	r, _ = h.svc.Reconcile(ctx, "EUR")
	if r.Drift != -10 || r.PendingMoves != 0 {
		t.Fatalf("Reconcile() = %+v, want drift -10 with nothing pending", r)
	}
}
