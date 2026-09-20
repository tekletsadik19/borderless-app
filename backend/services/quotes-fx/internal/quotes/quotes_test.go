package quotes

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestCompute_DeductsFeeThenConverts(t *testing.T) {
	// 200.00 EUR, 1.5% fee = 3.00 EUR, net 197.00 EUR, rate 165.0 -> 32505.00 ETB
	fee, receive := Compute(Money{AmountMinorUnits: 20000, Currency: "EUR"}, 165.0, FeeRate)

	if fee.AmountMinorUnits != 300 {
		t.Fatalf("fee = %d minor units, want 300 (3.00 EUR)", fee.AmountMinorUnits)
	}
	if fee.Currency != "EUR" {
		t.Fatalf("fee currency = %s, want EUR", fee.Currency)
	}
	if receive.AmountMinorUnits != 3250500 {
		t.Fatalf("receive = %d minor units, want 3250500 (32505.00 ETB)", receive.AmountMinorUnits)
	}
	if receive.Currency != "ETB" {
		t.Fatalf("receive currency = %s, want ETB", receive.Currency)
	}
}

func TestCompute_RoundsToNearestMinorUnit(t *testing.T) {
	// 33.33 EUR at 1.5% fee = 0.49995 -> rounds to 50 (0.50 EUR).
	fee, _ := Compute(Money{AmountMinorUnits: 3333, Currency: "EUR"}, 100.0, FeeRate)
	if fee.AmountMinorUnits != 50 {
		t.Fatalf("fee = %d, want 50 (rounded from 49.995)", fee.AmountMinorUnits)
	}
}

// fakeRateSource and fakeStore let Service be tested without a
// database or clock dependency.
type fakeRateSource struct {
	rate float64
	err  error
}

func (f *fakeRateSource) CurrentRate(context.Context) (float64, error) {
	return f.rate, f.err
}

type fakeStore struct {
	quotes map[string]Quote
}

func newFakeStore() *fakeStore {
	return &fakeStore{quotes: make(map[string]Quote)}
}

func (f *fakeStore) Insert(_ context.Context, q Quote) error {
	f.quotes[q.ID] = q
	return nil
}

func (f *fakeStore) Get(_ context.Context, id string) (Quote, bool, error) {
	q, found := f.quotes[id]
	return q, found, nil
}

func (f *fakeStore) Lock(_ context.Context, id string, newExpiresAt time.Time) (Quote, error) {
	q, found := f.quotes[id]
	if !found {
		return Quote{}, ErrQuoteNotFound
	}
	q.Locked = true
	q.ExpiresAt = newExpiresAt
	f.quotes[id] = q
	return q, nil
}

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func sequentialIDs() IDGenerator {
	n := 0
	return func() string {
		n++
		return "q" + strconv.Itoa(n)
	}
}

func TestService_GetQuote_PersistsUnlockedWithShortExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	svc := New(&fakeRateSource{rate: 165.0}, store, sequentialIDs(), fixedClock(now))

	quote, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}
	if quote.Locked {
		t.Fatal("Locked = true, want false for a freshly-quoted, unlocked quote")
	}
	wantExpiry := now.Add(UnlockedValidity)
	if !quote.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("ExpiresAt = %v, want %v", quote.ExpiresAt, wantExpiry)
	}

	stored, found, err := store.Get(context.Background(), quote.ID)
	if err != nil || !found {
		t.Fatalf("quote was not persisted: found=%v err=%v", found, err)
	}
	if stored.ExchangeRate != 165.0 {
		t.Fatalf("stored ExchangeRate = %v, want 165.0", stored.ExchangeRate)
	}
}

func TestService_GetQuote_RateSourceError_Propagates(t *testing.T) {
	svc := New(&fakeRateSource{err: errors.New("rate feed down")}, newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	_, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err == nil {
		t.Fatal("GetQuote() error = nil, want the rate source's error to propagate")
	}
}

func TestService_LockRate_ExtendsExpiryAndMarksLocked(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	svc := New(&fakeRateSource{rate: 165.0}, store, sequentialIDs(), fixedClock(now))

	quote, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}

	locked, err := svc.LockRate(context.Background(), quote.ID)
	if err != nil {
		t.Fatalf("LockRate() error = %v", err)
	}
	if !locked.Locked {
		t.Fatal("Locked = false after LockRate(), want true")
	}
	wantExpiry := now.Add(LockedValidity)
	if !locked.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("ExpiresAt after lock = %v, want %v", locked.ExpiresAt, wantExpiry)
	}
	// The rate/fee/receive amount must be untouched by locking.
	if locked.ExchangeRate != quote.ExchangeRate || locked.Fee != quote.Fee || locked.ReceiveAmount != quote.ReceiveAmount {
		t.Fatal("LockRate() changed the quote's financial figures — it must only extend validity")
	}
}

func TestService_LockRate_UnknownQuoteID_ReturnsNotFound(t *testing.T) {
	svc := New(&fakeRateSource{rate: 165.0}, newFakeStore(), sequentialIDs(), fixedClock(time.Now()))

	_, err := svc.LockRate(context.Background(), "does-not-exist")
	if !errors.Is(err, ErrQuoteNotFound) {
		t.Fatalf("LockRate() error = %v, want ErrQuoteNotFound", err)
	}
}

func TestService_LockRate_ExpiredQuote_Rejected(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	svc := New(&fakeRateSource{rate: 165.0}, store, sequentialIDs(), fixedClock(now))

	quote, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}

	// Advance the clock past the quote's unlocked validity window.
	svc.Now = fixedClock(now.Add(UnlockedValidity + time.Second))

	_, err = svc.LockRate(context.Background(), quote.ID)
	if !errors.Is(err, ErrQuoteExpired) {
		t.Fatalf("LockRate() on an expired quote error = %v, want ErrQuoteExpired", err)
	}
}

// TestService_LockRate_HonorsSnapshotDespiteRateChange proves the
// acceptance criterion: a locked quote's figures don't change even if
// the underlying rate moves before the lock expires.
func TestService_LockRate_HonorsSnapshotDespiteRateChange(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	rates := &fakeRateSource{rate: 165.0}
	svc := New(rates, store, sequentialIDs(), fixedClock(now))

	quote, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}

	// The market rate moves before the sender confirms.
	rates.rate = 170.0

	locked, err := svc.LockRate(context.Background(), quote.ID)
	if err != nil {
		t.Fatalf("LockRate() error = %v", err)
	}
	if locked.ExchangeRate != 165.0 {
		t.Fatalf("locked.ExchangeRate = %v, want 165.0 (the rate at quote time, not the current 170.0)", locked.ExchangeRate)
	}
	if locked.ReceiveAmount != quote.ReceiveAmount {
		t.Fatal("locked.ReceiveAmount changed after a rate move — the whole point of locking is that it must not")
	}
}

func TestService_GetLockedQuote_OnlyAfterLock(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := New(&fakeRateSource{rate: 165.0}, newFakeStore(), sequentialIDs(), fixedClock(now))

	quote, err := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}

	if _, err := svc.GetLockedQuote(context.Background(), quote.ID); !errors.Is(err, ErrQuoteNotLocked) {
		t.Fatalf("GetLockedQuote() before lock error = %v, want ErrQuoteNotLocked", err)
	}

	if _, err := svc.LockRate(context.Background(), quote.ID); err != nil {
		t.Fatalf("LockRate() error = %v", err)
	}
	got, err := svc.GetLockedQuote(context.Background(), quote.ID)
	if err != nil {
		t.Fatalf("GetLockedQuote() after lock error = %v", err)
	}
	if got.ReceiveAmount != quote.ReceiveAmount {
		t.Fatal("GetLockedQuote() returned different figures than the original quote")
	}
}

func TestService_GetLockedQuote_ExpiredAndUnknown(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := New(&fakeRateSource{rate: 165.0}, newFakeStore(), sequentialIDs(), fixedClock(now))

	quote, _ := svc.GetQuote(context.Background(), Money{AmountMinorUnits: 20000, Currency: "EUR"})
	if _, err := svc.LockRate(context.Background(), quote.ID); err != nil {
		t.Fatalf("LockRate() error = %v", err)
	}

	svc.Now = fixedClock(now.Add(LockedValidity + time.Second))
	if _, err := svc.GetLockedQuote(context.Background(), quote.ID); !errors.Is(err, ErrQuoteExpired) {
		t.Fatalf("GetLockedQuote() after expiry error = %v, want ErrQuoteExpired", err)
	}
	if _, err := svc.GetLockedQuote(context.Background(), "nope"); !errors.Is(err, ErrQuoteNotFound) {
		t.Fatalf("GetLockedQuote() unknown error = %v, want ErrQuoteNotFound", err)
	}
}
