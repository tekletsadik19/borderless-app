package wallet

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"
)

// ---- fakes ----

type acct struct{ ownerType, ownerID, currency, accountType string }

// fakeLedger is an in-memory double-entry ledger with the real one's
// guarantees that matter here: per-(key, account) idempotency, a balanced
// check per currency, and guarded debits that never overdraw.
type fakeLedger struct {
	accounts map[string]acct // id -> identity
	byIdent  map[acct]string
	posted   map[[2]string]bool
	balance  map[string]int64 // account id -> credits - debits
	txs      int
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{accounts: map[string]acct{}, byIdent: map[acct]string{}, posted: map[[2]string]bool{}, balance: map[string]int64{}}
}

func (l *fakeLedger) EnsureAccount(_ context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	a := acct{ownerType, ownerID, currency, accountType}
	if id, ok := l.byIdent[a]; ok {
		return id, nil
	}
	id := "acct-" + string(rune('a'+len(l.accounts)))
	l.accounts[id], l.byIdent[a] = a, id
	return id, nil
}

func (l *fakeLedger) Post(_ context.Context, _ string, entries []LedgerEntry) error {
	net := map[string]int64{}
	for _, e := range entries {
		if e.Debit {
			net[e.Amount.Currency] += e.Amount.AmountMinorUnits
		} else {
			net[e.Amount.Currency] -= e.Amount.AmountMinorUnits
		}
	}
	for c, n := range net {
		if n != 0 {
			return errors.New("fake ledger: unbalanced in " + c)
		}
	}
	pending := map[string]int64{}
	for _, e := range entries {
		if l.posted[[2]string{e.IdempotencyKey, e.AccountID}] || !e.RequireSufficientFunds {
			continue
		}
		pending[e.AccountID] += e.Amount.AmountMinorUnits
		if l.balance[e.AccountID] < pending[e.AccountID] {
			return ErrLedgerInsufficientFunds
		}
	}
	for _, e := range entries {
		k := [2]string{e.IdempotencyKey, e.AccountID}
		if l.posted[k] {
			continue
		}
		l.posted[k] = true
		if e.Debit {
			l.balance[e.AccountID] -= e.Amount.AmountMinorUnits
		} else {
			l.balance[e.AccountID] += e.Amount.AmountMinorUnits
		}
	}
	l.txs++
	return nil
}

func (l *fakeLedger) Balances(_ context.Context, ownerType, ownerID, accountType string) ([]Money, error) {
	var out []Money
	for id, a := range l.accounts {
		if a.ownerType == ownerType && a.ownerID == ownerID && a.accountType == accountType {
			out = append(out, Money{a.currency, l.balance[id]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, nil
}

// of returns a user's balance of one account type in one currency.
func (l *fakeLedger) of(user, accountType, currency string) int64 {
	for _, m := range mustBalances(l, user, accountType) {
		if m.Currency == currency {
			return m.AmountMinorUnits
		}
	}
	return 0
}

func mustBalances(l *fakeLedger, user, accountType string) []Money {
	out, _ := l.Balances(context.Background(), "user", ownerUUID("user:"+user), accountType)
	return out
}

// total is the sum of every account in a currency; double entry means it is always zero.
func (l *fakeLedger) total(currency string) int64 {
	var sum int64
	for id, a := range l.accounts {
		if a.currency == currency {
			sum += l.balance[id]
		}
	}
	return sum
}

type fakePayIn struct {
	result PayInResult
	err    error
	calls  []string
	amount Money
	key    string
}

func (p *fakePayIn) Collect(_ context.Context, key, partner string, amount Money) (PayInResult, error) {
	p.calls, p.amount, p.key = append(p.calls, partner), amount, key
	return p.result, p.err
}

type fakeStore struct{ rows []Entry }

func (s *fakeStore) Find(_ context.Context, user, ref string) (Entry, bool, error) {
	for _, e := range s.rows {
		if e.UserID == user && e.Reference == ref {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

func (s *fakeStore) Insert(_ context.Context, e Entry) error {
	if _, found, _ := s.Find(context.Background(), e.UserID, e.Reference); !found {
		s.rows = append(s.rows, e)
	}
	return nil
}

func (s *fakeStore) List(_ context.Context, user string, limit int) ([]Entry, error) {
	var out []Entry
	for i := len(s.rows) - 1; i >= 0; i-- {
		e := s.rows[i]
		if e.UserID == user && e.Kind != KindDebit {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type harness struct {
	svc    *Service
	ledger *fakeLedger
	payIn  *fakePayIn
	store  *fakeStore
}

func newHarness() *harness {
	h := &harness{ledger: newFakeLedger(), payIn: &fakePayIn{result: PayInResult{Settled: true, Simulated: true}}, store: &fakeStore{}}
	h.svc = New(h.ledger, h.payIn, h.store, func() time.Time { return time.Unix(1_700_000_000, 0) })
	return h
}

func eur(n int64) Money { return Money{"EUR", n} }

const user = "user-1"

// settle wraps a call returning (Result, error) and fails the test unless
// the move settled: settle(t)(h.svc.TopUp(...)).
func settle(t *testing.T) func(Result, error) Result {
	return func(r Result, err error) Result {
		t.Helper()
		if err != nil || !r.Settled {
			t.Fatalf("want a settled move, got %+v, %v", r, err)
		}
		return r
	}
}

// ---- tests ----

func TestTopUp_BankCreditsExactlyTheAmount(t *testing.T) {
	h := newHarness()
	r := settle(t)(mustTopUp(h, "k1", MethodBank, eur(10_000)))
	if r.Balance != eur(10_000) || r.Charged != eur(10_000) {
		t.Fatalf("balance/charged = %v / %v, want 100.00 / 100.00", r.Balance, r.Charged)
	}
	if h.payIn.calls[0] != "sepa_demo_bank" || h.payIn.amount != eur(10_000) {
		t.Fatalf("pay-in called with %v %v", h.payIn.calls, h.payIn.amount)
	}
	if got := h.ledger.total("EUR"); got != 0 {
		t.Fatalf("ledger does not net to zero: %d", got)
	}
}

func TestTopUp_CardChargesTheFeeOnTopAndBooksItAsRevenue(t *testing.T) {
	h := newHarness()
	r := settle(t)(mustTopUp(h, "k1", MethodCard, eur(10_000)))
	if r.Charged != eur(10_100) || r.Balance != eur(10_000) {
		t.Fatalf("charged/balance = %v / %v, want 101.00 / 100.00 (1%% on top)", r.Charged, r.Balance)
	}
	if h.payIn.calls[0] != "card_demo" || h.payIn.amount != eur(10_100) {
		t.Fatalf("the partner must be charged amount+fee, got %v %v", h.payIn.calls, h.payIn.amount)
	}
	if got := h.ledger.total("EUR"); got != 0 {
		t.Fatalf("ledger does not net to zero: %d", got)
	}
}

func TestTopUp_RetryWithTheSameKeyMovesOnce(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "same", MethodBank, eur(5_000)))
	r := settle(t)(mustTopUp(h, "same", MethodBank, eur(5_000)))
	if r.Balance != eur(5_000) {
		t.Fatalf("balance after a retry = %v, want 50.00 (not doubled)", r.Balance)
	}
	if len(h.payIn.calls) != 1 {
		t.Fatalf("the partner was charged %d times for one top-up", len(h.payIn.calls))
	}
}

func TestTopUp_AKeyReusedForADifferentAmountIsRefused(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "k", MethodBank, eur(5_000)))
	if _, err := h.svc.TopUp(context.Background(), user, "k", MethodBank, eur(9_000)); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("err = %v, want ErrKeyReused", err)
	}
}

func TestTopUp_ADeclinedPaymentCreditsNothing(t *testing.T) {
	h := newHarness()
	h.payIn.result = PayInResult{Settled: false, Reason: ReasonDeclined, Simulated: true}
	r, err := mustTopUp(h, "k", MethodCard, eur(5_000))
	if err != nil || r.Settled || r.Reason != ReasonDeclined {
		t.Fatalf("got %+v, %v; want a DECLINED failure", r, err)
	}
	if got := h.ledger.of(user, "wallet", "EUR"); got != 0 {
		t.Fatalf("a declined top-up credited %d", got)
	}
	if len(h.store.rows) != 0 {
		t.Fatal("a declined top-up must not be recorded as done (the user may retry the same key)")
	}
}

func TestTopUp_RejectsBadInput(t *testing.T) {
	h := newHarness()
	for name, c := range map[string]struct {
		key    string
		method Method
		amount Money
	}{
		"no key":           {"", MethodBank, eur(100)},
		"zero":             {"k", MethodBank, eur(0)},
		"negative":         {"k", MethodBank, eur(-5)},
		"too large":        {"k", MethodBank, eur(MaxMoveMinorUnits + 1)},
		"unknown currency": {"k", MethodBank, Money{"XXX", 100}},
		"unknown method":   {"k", Method("cash"), eur(100)},
	} {
		if _, err := h.svc.TopUp(context.Background(), user, c.key, c.method, c.amount); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if len(h.payIn.calls) != 0 {
		t.Fatal("invalid requests must never reach the partner")
	}
}

func TestDebit_TakesMoneyIntoInFlightAndNeverOverdraws(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(10_000)))

	r := settle(t)(mustDebit(h, "d1", eur(4_000)))
	if r.Balance != eur(6_000) || h.ledger.of(user, "suspense", "EUR") != 4_000 {
		t.Fatalf("wallet %v / in flight %d, want 60.00 / 40.00", r.Balance, h.ledger.of(user, "suspense", "EUR"))
	}

	over, err := mustDebit(h, "d2", eur(6_001))
	if err != nil || over.Settled || over.Reason != ReasonInsufficientFunds || over.Balance != eur(6_000) {
		t.Fatalf("over-debit = %+v, %v; want INSUFFICIENT_FUNDS and the balance unchanged", over, err)
	}
	exact := settle(t)(mustDebit(h, "d3", eur(6_000)))
	if exact.Balance != eur(0) {
		t.Fatalf("debiting exactly the balance left %v", exact.Balance)
	}
}

func TestDebit_RetryMovesOnce(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(10_000)))
	settle(t)(mustDebit(h, "d", eur(3_000)))
	r := settle(t)(mustDebit(h, "d", eur(3_000)))
	if r.Balance != eur(7_000) {
		t.Fatalf("a retried debit took twice: balance %v", r.Balance)
	}
}

func TestRefund_ReturnsOnlyWhatIsInFlight(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(10_000)))
	settle(t)(mustDebit(h, "d", eur(4_000)))

	back := settle(t)(mustRefund(h, "r1", eur(4_000)))
	if back.Balance != eur(10_000) {
		t.Fatalf("balance after refund = %v, want 100.00", back.Balance)
	}

	// Nothing is in flight now: refunding again would mint money.
	mint, err := mustRefund(h, "r2", eur(1))
	if err != nil || mint.Settled || mint.Reason != ReasonInsufficientFunds {
		t.Fatalf("a refund with nothing in flight = %+v, %v; it must be refused", mint, err)
	}
	if got := h.ledger.of(user, "wallet", "EUR"); got != 10_000 {
		t.Fatalf("wallet = %d after a refused refund, want 10000", got)
	}
}

func TestRefund_ShowsInHistoryButDebitDoesNot(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodCard, eur(10_000)))
	settle(t)(mustDebit(h, "d", eur(4_000)))
	settle(t)(mustRefund(h, "r", eur(4_000)))

	got, _ := h.svc.History(context.Background(), user, 0)
	if len(got) != 2 || got[0].Kind != KindRefund || got[1].Kind != KindTopUp || got[1].Method != MethodCard {
		t.Fatalf("history = %+v, want refund then card top-up", got)
	}
}

func TestConvert_MovesBetweenBalancesAtTheServersRate(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(20_000)))

	from := eur(10_000)
	to := Money{"USD", ExpectedConversion(from, "USD")} // (100.00 - 0.5%) * 165/142 = 99.50 * 1.162
	if to.AmountMinorUnits != 11_562 {
		t.Fatalf("expected conversion = %d, want 11562", to.AmountMinorUnits)
	}
	r := settle(t)(mustConvert(h, "c", from, to))
	if r.Balance != eur(10_000) || r.Balance2 != to {
		t.Fatalf("balances after = %v / %v, want 100.00 EUR / %v", r.Balance, r.Balance2, to)
	}
	if h.ledger.total("EUR") != 0 || h.ledger.total("USD") != 0 {
		t.Fatalf("each currency must net to zero: EUR %d, USD %d", h.ledger.total("EUR"), h.ledger.total("USD"))
	}
	again := settle(t)(mustConvert(h, "c", from, to))
	if again.Balance != eur(10_000) {
		t.Fatalf("a retried conversion moved twice: %v", again.Balance)
	}
}

func TestConvert_RefusesARateTheClientMadeUp(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(20_000)))
	r, err := mustConvert(h, "c", eur(10_000), Money{"USD", 99_999})
	if err != nil || r.Settled || r.Reason != ReasonRateMismatch {
		t.Fatalf("got %+v, %v; want RATE_MISMATCH", r, err)
	}
	if got := h.ledger.of(user, "wallet", "USD"); got != 0 {
		t.Fatalf("a refused conversion credited %d USD", got)
	}
}

func TestConvert_CannotSpendMoreThanHeld(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(1_000)))
	from := eur(1_001)
	r, err := mustConvert(h, "c", from, Money{"USD", ExpectedConversion(from, "USD")})
	if err != nil || r.Settled || r.Reason != ReasonInsufficientFunds {
		t.Fatalf("got %+v, %v; want INSUFFICIENT_FUNDS", r, err)
	}
}

func TestMoneyOfOneUserIsInvisibleToAnother(t *testing.T) {
	h := newHarness()
	settle(t)(mustTopUp(h, "fund", MethodBank, eur(10_000)))
	if r, err := h.svc.Debit(context.Background(), "user-2", "d", eur(1)); err != nil || r.Settled {
		t.Fatalf("user-2 spent user-1's money: %+v, %v", r, err)
	}
	if got, _ := h.svc.History(context.Background(), "user-2", 10); len(got) != 0 {
		t.Fatalf("user-2 sees %d entries of user-1", len(got))
	}
}

func mustTopUp(h *harness, key string, m Method, a Money) (Result, error) {
	return h.svc.TopUp(context.Background(), user, key, m, a)
}
func mustDebit(h *harness, key string, a Money) (Result, error) {
	return h.svc.Debit(context.Background(), user, key, a)
}
func mustRefund(h *harness, key string, a Money) (Result, error) {
	return h.svc.Refund(context.Background(), user, key, a)
}
func mustConvert(h *harness, key string, from, to Money) (Result, error) {
	return h.svc.Convert(context.Background(), user, key, from, to)
}

func TestBalances_ANewUserHoldsZeroInEveryCoreCurrency(t *testing.T) {
	h := newHarness()
	got, err := h.svc.Balances(context.Background(), "brand-new")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Money{{"EUR", 0}, {"USD", 0}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBalances_CoreFirstZeroFilledThenOthersSorted(t *testing.T) {
	h := newHarness()
	for currency, amount := range map[string]int64{"SEK": 500, "GBP": 70, "USD": 900} {
		id, _ := h.ledger.EnsureAccount(context.Background(), "user", ownerUUID("user:"+user), currency, "wallet")
		h.ledger.balance[id] = amount
	}
	got, err := h.svc.Balances(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Money{{"EUR", 0}, {"USD", 900}, {"GBP", 70}, {"SEK", 500}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
