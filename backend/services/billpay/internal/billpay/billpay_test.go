package billpay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/billpay/internal/biller"
)

type memStore struct {
	mu   sync.Mutex
	rows map[string]*Payment
}

func (m *memStore) Insert(_ context.Context, p Payment) (Payment, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.UserID == p.UserID && r.Key == p.Key {
			return *r, false, nil
		}
	}
	m.rows[p.ID] = &p
	return p, true, nil
}
func (m *memStore) Get(_ context.Context, u, id string) (Payment, error) {
	if r, ok := m.rows[id]; ok && r.UserID == u {
		return *r, nil
	}
	return Payment{}, ErrNotFound
}
func (m *memStore) Reload(_ context.Context, id string) (Payment, error) { return *m.rows[id], nil }
func (m *memStore) List(context.Context, string, int) ([]Payment, error) { return nil, nil }
func (m *memStore) Advance(_ context.Context, id string, from, to Stage, u Update) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.rows[id]
	if r.Stage != from {
		return false, nil
	}
	r.Stage = to
	if u.FailureReason != "" {
		r.FailureReason = u.FailureReason
	}
	if u.VoucherCode != "" {
		r.VoucherCode = u.VoucherCode
	}
	return true, nil
}
func (m *memStore) ClaimOpen(context.Context, time.Duration, time.Duration, int) ([]Payment, error) {
	var out []Payment
	for _, r := range m.rows {
		if r.Stage.Open() {
			out = append(out, *r)
		}
	}
	return out, nil
}

type fakeWallet struct {
	balance        int64
	holds, release map[string]int64
}

func (w *fakeWallet) Hold(_ context.Context, _, key string, n int64) (WalletResult, error) {
	if _, done := w.holds[key]; done {
		return WalletResult{Settled: true}, nil
	}
	if w.balance < n {
		return WalletResult{Reason: "INSUFFICIENT_FUNDS"}, nil
	}
	w.balance -= n
	w.holds[key] = n
	return WalletResult{Settled: true}, nil
}
func (w *fakeWallet) Release(_ context.Context, _, key string, n int64) (WalletResult, error) {
	if _, done := w.release[key]; !done {
		w.balance += n
		w.release[key] = n
	}
	return WalletResult{Settled: true}, nil
}

type fakeLedger struct{ posts map[string][]Entry }

func (l *fakeLedger) EnsureAccount(_ context.Context, t, id, cur, typ string) (string, error) {
	return t + "/" + typ + "/" + id[:4], nil
}
func (l *fakeLedger) Post(_ context.Context, tx string, e []Entry) error {
	if _, err := uuid.Parse(tx); err != nil {
		return err // the real ledger insists on a UUID transaction id
	}
	l.posts[tx] = e
	return nil
}

type fixedRate float64

func (r fixedRate) Rate(context.Context) (float64, error) { return float64(r), nil }

type env struct {
	svc *Service
	w   *fakeWallet
	l   *fakeLedger
	st  *memStore
}

func newEnv(balance int64) env {
	st := &memStore{rows: map[string]*Payment{}}
	w := &fakeWallet{balance: balance, holds: map[string]int64{}, release: map[string]int64{}}
	l := &fakeLedger{posts: map[string][]Entry{}}
	return env{&Service{Store: st, Wallet: w, Ledger: l, Rates: fixedRate(150), Biller: &biller.Simulated{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, w, l, st}
}

func req(ref string) Request {
	return Request{User: "u", Key: "k1", BillerID: "eeu", Reference: ref, ConfirmedName: "Abebe K.", AmountETB: 1500_00, MaxPayEUR: 11_00}
}

func TestPrice(t *testing.T) {
	q := price(1500_00, 150) // 1500 birr at 150 = EUR 10.00; fee 10 cents
	if q.PayEUR != 1010 || q.FeeEUR != 10 {
		t.Fatalf("%+v", q)
	}
}

func TestPay_HappyPath_BooksBalancedLedger(t *testing.T) {
	e := newEnv(100_00)
	p, err := e.svc.Pay(context.Background(), req("123456"))
	if err != nil || p.Stage != Paid {
		t.Fatalf("%v %v", p.Stage, err)
	}
	if e.w.balance != 100_00-1010 {
		t.Fatalf("balance %d", e.w.balance)
	}
	var debit, credit int64
	for _, en := range e.l.posts[deterministicUUID("tx:billpay:"+p.ID)] {
		if en.Debit {
			debit += en.AmountMinor
		} else {
			credit += en.AmountMinor
		}
	}
	if debit != 1010 || credit != 1010 {
		t.Fatalf("unbalanced: debit %d credit %d", debit, credit)
	}
}

func TestPay_RetryWithSameKeyTakesMoneyOnce(t *testing.T) {
	e := newEnv(100_00)
	a, _ := e.svc.Pay(context.Background(), req("123456"))
	b, err := e.svc.Pay(context.Background(), req("123456"))
	if err != nil || a.ID != b.ID || len(e.w.holds) != 1 || e.w.balance != 100_00-1010 {
		t.Fatalf("retry: %v ids %s/%s holds=%d balance=%d", err, a.ID, b.ID, len(e.w.holds), e.w.balance)
	}
	other := req("999111")
	if _, err := e.svc.Pay(context.Background(), other); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("same key, different payment: %v", err)
	}
}

func TestPay_InsufficientFundsFailsCleanly(t *testing.T) {
	e := newEnv(5_00)
	p, err := e.svc.Pay(context.Background(), req("123456"))
	if err != nil || p.Stage != Failed || p.FailureReason != InsufficientFunds {
		t.Fatalf("%v %q %v", p.Stage, p.FailureReason, err)
	}
	if len(e.l.posts) != 0 || e.w.balance != 5_00 {
		t.Fatal("money or ledger moved")
	}
}

func TestPay_BillerDeclinedReleasesTheMoney(t *testing.T) {
	e := newEnv(100_00)
	p, err := e.svc.Pay(context.Background(), req("1239999")) // ends 9999: declined
	if err != nil || p.Stage != Failed || p.FailureReason != BillerDeclined {
		t.Fatalf("%v %q %v", p.Stage, p.FailureReason, err)
	}
	if e.w.balance != 100_00 || len(e.l.posts) != 0 {
		t.Fatalf("balance %d posts %d", e.w.balance, len(e.l.posts))
	}
}

// A timeout leaves the payment open and the money held: no refund (the biller
// may have been paid) and no error to the sender. The sweeper finishes it.
func TestPay_SlowBillerStaysPendingThenSweepFinishes(t *testing.T) {
	e := newEnv(100_00)
	p, err := e.svc.Pay(context.Background(), req("1238888")) // ends 8888: times out once
	if err != nil || !p.Stage.Open() {
		t.Fatalf("%v %v", p.Stage, err)
	}
	if e.w.balance != 100_00-1010 || len(e.w.release) != 0 {
		t.Fatal("money was refunded on an unknown outcome")
	}
	n, err := e.svc.Sweep(context.Background(), 0)
	if err != nil || n != 1 {
		t.Fatalf("sweep %d %v", n, err)
	}
	if got, _ := e.st.Reload(context.Background(), p.ID); got.Stage != Paid || len(e.w.holds) != 1 {
		t.Fatalf("%s holds=%d", got.Stage, len(e.w.holds))
	}
}

func TestPay_PriceAboveMaxIsRefusedBeforeAnythingMoves(t *testing.T) {
	e := newEnv(100_00)
	r := req("123456")
	r.MaxPayEUR = 9_00
	if _, err := e.svc.Pay(context.Background(), r); !errors.Is(err, ErrPriceMoved) {
		t.Fatalf("%v", err)
	}
	if len(e.st.rows) != 0 || e.w.balance != 100_00 {
		t.Fatal("something was stored or taken")
	}
}

func TestPay_Validation(t *testing.T) {
	e := newEnv(100_00)
	bad := map[string]func(*Request){
		"too small":    func(r *Request) { r.AmountETB = 10_00 },
		"too large":    func(r *Request) { r.AmountETB = MaxETB + 1 },
		"no name":      func(r *Request) { r.ConfirmedName = "" },
		"no key":       func(r *Request) { r.Key = "" },
		"no max":       func(r *Request) { r.MaxPayEUR = 0 },
		"bad biller":   func(r *Request) { r.BillerID = "nope" },
		"no reference": func(r *Request) { r.Reference = "  " },
	}
	for name, m := range bad {
		r := req("123456")
		m(&r)
		if _, err := e.svc.Pay(context.Background(), r); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestVoucherCodeAppearsOnlyOnVouchers(t *testing.T) {
	e := newEnv(100_00)
	r := req("0911223344")
	r.BillerID, r.Key = "shoa-voucher", "kv"
	p, _ := e.svc.Pay(context.Background(), r)
	if p.Stage != Paid || p.VoucherCode == "" {
		t.Fatalf("%v %q", p.Stage, p.VoucherCode)
	}
	q := req("123456")
	q.Key = "kb"
	if p2, _ := e.svc.Pay(context.Background(), q); p2.VoucherCode != "" {
		t.Fatal("a non-voucher got a code")
	}
}
