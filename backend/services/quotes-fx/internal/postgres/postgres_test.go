// Integration tests against a real Postgres. Skipped unless
// QUOTES_FX_TEST_DATABASE_URL is set — see this service's README.
package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/quotes-fx/internal/quotes"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("QUOTES_FX_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("QUOTES_FX_TEST_DATABASE_URL not set — skipping Postgres integration test")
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

func TestRateStore_CurrentRate_ReturnsSeedRate(t *testing.T) {
	pool := testPool(t)
	store := NewRateStore(pool)

	rate, err := store.CurrentRate(context.Background())
	if err != nil {
		t.Fatalf("CurrentRate() error = %v", err)
	}
	if rate <= 0 {
		t.Fatalf("CurrentRate() = %v, want a positive seeded rate", rate)
	}
}

func TestRateStore_UpdateRate_ThenCurrentRate_RoundTrips(t *testing.T) {
	pool := testPool(t)
	store := NewRateStore(pool)

	if err := store.UpdateRate(context.Background(), 172.5); err != nil {
		t.Fatalf("UpdateRate() error = %v", err)
	}

	rate, err := store.CurrentRate(context.Background())
	if err != nil {
		t.Fatalf("CurrentRate() error = %v", err)
	}
	if rate != 172.5 {
		t.Fatalf("CurrentRate() = %v, want 172.5", rate)
	}
}

func newTestQuote(id string, expiresAt time.Time) quotes.Quote {
	return quotes.Quote{
		ID:            id,
		SendAmount:    quotes.Money{AmountMinorUnits: 20000, Currency: "EUR"},
		Fee:           quotes.Money{AmountMinorUnits: 300, Currency: "EUR"},
		ExchangeRate:  165.0,
		ReceiveAmount: quotes.Money{AmountMinorUnits: 3250500, Currency: "ETB"},
		Locked:        false,
		CreatedAt:     time.Now().UTC().Truncate(time.Microsecond),
		ExpiresAt:     expiresAt.UTC().Truncate(time.Microsecond),
	}
}

func TestQuoteStore_InsertThenGet_RoundTrips(t *testing.T) {
	pool := testPool(t)
	store := NewQuoteStore(pool)

	q := newTestQuote(uuid.NewString(), time.Now().Add(time.Minute))
	if err := store.Insert(context.Background(), q); err != nil {
		t.Fatalf("Insert() error = %v", err)
	}

	got, found, err := store.Get(context.Background(), q.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !found {
		t.Fatal("Get() found = false, want true")
	}
	if got.ExchangeRate != q.ExchangeRate || got.ReceiveAmount != q.ReceiveAmount {
		t.Fatalf("Get() = %+v, want a round trip of %+v", got, q)
	}
}

func TestQuoteStore_Get_UnknownID_NotFound(t *testing.T) {
	pool := testPool(t)
	store := NewQuoteStore(pool)

	_, found, err := store.Get(context.Background(), uuid.NewString())
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if found {
		t.Fatal("Get() found = true for an unknown ID, want false")
	}
}

func TestQuoteStore_Lock_NotYetExpired_Succeeds(t *testing.T) {
	pool := testPool(t)
	store := NewQuoteStore(pool)

	q := newTestQuote(uuid.NewString(), time.Now().Add(time.Minute))
	if err := store.Insert(context.Background(), q); err != nil {
		t.Fatalf("Insert() error = %v", err)
	}

	newExpiry := time.Now().Add(15 * time.Minute).UTC().Truncate(time.Microsecond)
	locked, err := store.Lock(context.Background(), q.ID, newExpiry)
	if err != nil {
		t.Fatalf("Lock() error = %v", err)
	}
	if !locked.Locked {
		t.Fatal("Lock() returned Locked = false")
	}
	if !locked.ExpiresAt.Equal(newExpiry) {
		t.Fatalf("Lock() ExpiresAt = %v, want %v", locked.ExpiresAt, newExpiry)
	}
}

func TestQuoteStore_Lock_AlreadyExpired_Rejected(t *testing.T) {
	pool := testPool(t)
	store := NewQuoteStore(pool)

	q := newTestQuote(uuid.NewString(), time.Now().Add(-time.Minute)) // already expired
	if err := store.Insert(context.Background(), q); err != nil {
		t.Fatalf("Insert() error = %v", err)
	}

	_, err := store.Lock(context.Background(), q.ID, time.Now().Add(15*time.Minute))
	if !errors.Is(err, quotes.ErrQuoteExpired) {
		t.Fatalf("Lock() on an expired quote error = %v, want ErrQuoteExpired", err)
	}
}
