// Integration tests against a real Postgres. Skipped unless
// PARTNER_ADAPTERS_TEST_DATABASE_URL is set — see this service's
// README for how to run these locally.
package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("PARTNER_ADAPTERS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PARTNER_ADAPTERS_TEST_DATABASE_URL not set — skipping Postgres integration test")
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

func TestRegistryStore_GetMode_DefaultsToNotFound(t *testing.T) {
	pool := testPool(t)
	store := NewRegistryStore(pool)

	_, found, err := store.GetMode(context.Background(), "PAYOUT", "unconfigured-partner-"+uuid.NewString())
	if err != nil {
		t.Fatalf("GetMode() error = %v", err)
	}
	if found {
		t.Fatal("GetMode() found = true, want false for a never-configured partner")
	}
}

func TestRegistryStore_SetMode_ThenGetMode_RoundTrips(t *testing.T) {
	pool := testPool(t)
	store := NewRegistryStore(pool)
	partnerID := "telebirr-" + uuid.NewString()

	if err := store.SetMode(context.Background(), "PAYOUT", partnerID, adapters.ModeLiveSandbox); err != nil {
		t.Fatalf("SetMode() error = %v", err)
	}

	mode, found, err := store.GetMode(context.Background(), "PAYOUT", partnerID)
	if err != nil {
		t.Fatalf("GetMode() error = %v", err)
	}
	if !found || mode != adapters.ModeLiveSandbox {
		t.Fatalf("GetMode() = (%v, %v), want (LiveSandbox, true)", mode, found)
	}

	// SetMode again with a different value proves it's an upsert, not
	// a duplicate-key error.
	if err := store.SetMode(context.Background(), "PAYOUT", partnerID, adapters.ModeLiveProd); err != nil {
		t.Fatalf("second SetMode() error = %v", err)
	}
	mode, _, err = store.GetMode(context.Background(), "PAYOUT", partnerID)
	if err != nil {
		t.Fatalf("GetMode() after update error = %v", err)
	}
	if mode != adapters.ModeLiveProd {
		t.Fatalf("GetMode() after update = %v, want LiveProd", mode)
	}
}

func TestRegistryStore_ActiveScenario_RespectsExpiry(t *testing.T) {
	pool := testPool(t)
	store := NewRegistryStore(pool)
	partnerID := "telebirr-" + uuid.NewString()

	if err := store.SetScenario(context.Background(), uuid.NewString(), "PAYOUT", partnerID, "*", "DOWN", time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("SetScenario() error = %v", err)
	}

	_, found, err := store.ActiveScenario(context.Background(), "PAYOUT", partnerID, "+251900000000")
	if err != nil {
		t.Fatalf("ActiveScenario() error = %v", err)
	}
	if found {
		t.Fatal("ActiveScenario() found = true for an already-expired override, want false")
	}
}

func TestRegistryStore_ActiveScenario_NotYetExpired(t *testing.T) {
	pool := testPool(t)
	store := NewRegistryStore(pool)
	partnerID := "telebirr-" + uuid.NewString()

	if err := store.SetScenario(context.Background(), uuid.NewString(), "PAYOUT", partnerID, "*", "DOWN", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("SetScenario() error = %v", err)
	}

	scenario, found, err := store.ActiveScenario(context.Background(), "PAYOUT", partnerID, "+251900000000")
	if err != nil {
		t.Fatalf("ActiveScenario() error = %v", err)
	}
	if !found || scenario != "DOWN" {
		t.Fatalf("ActiveScenario() = (%q, %v), want (DOWN, true)", scenario, found)
	}
}

func TestTransactionsStore_InsertPayIn_RetriedIdempotencyKey_ReturnsOriginal(t *testing.T) {
	pool := testPool(t)
	store := NewTransactionsStore(pool)

	idemKey := uuid.NewString()
	first, err := store.InsertPayIn(context.Background(), PayInRecord{
		ID: uuid.NewString(), IdempotencyKey: idemKey, PartnerID: "sepa_demo_bank",
		TransferID: "t1", AmountMinorUnits: 20000, Currency: "EUR",
		Status: "SETTLED", Simulated: true,
	})
	if err != nil {
		t.Fatalf("first InsertPayIn() error = %v", err)
	}

	// Retry with the same idempotency key but a *different* generated
	// row ID — the store must still return the original record.
	second, err := store.InsertPayIn(context.Background(), PayInRecord{
		ID: uuid.NewString(), IdempotencyKey: idemKey, PartnerID: "sepa_demo_bank",
		TransferID: "t1", AmountMinorUnits: 20000, Currency: "EUR",
		Status: "SETTLED", Simulated: true,
	})
	if err != nil {
		t.Fatalf("retried InsertPayIn() error = %v", err)
	}

	if first.ID != second.ID {
		t.Fatalf("retried InsertPayIn() returned a different record (ID %s vs %s) — idempotency is broken", second.ID, first.ID)
	}
}

func TestTransactionsStore_InsertPayIn_KeyReuseWithChangedAmountIsRejected(t *testing.T) {
	pool := testPool(t)
	store := NewTransactionsStore(pool)
	key := uuid.NewString()
	base := PayInRecord{ID: uuid.NewString(), IdempotencyKey: key, PartnerID: "sepa_demo_bank", TransferID: "t-payin-conflict", AmountMinorUnits: 20000, Currency: "EUR", Status: "PENDING", Simulated: true}
	if _, err := store.InsertPayIn(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	base.ID = uuid.NewString()
	base.AmountMinorUnits++
	if _, err := store.InsertPayIn(context.Background(), base); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed-amount retry error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestTransactionsStore_GetPayIn_NotFound(t *testing.T) {
	pool := testPool(t)
	store := NewTransactionsStore(pool)

	_, err := store.GetPayIn(context.Background(), uuid.NewString())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPayIn() error = %v, want ErrNotFound", err)
	}
}

func TestTransactionsStore_InsertPayout_RetriedIdempotencyKey_ReturnsOriginal(t *testing.T) {
	pool := testPool(t)
	store := NewTransactionsStore(pool)

	idemKey := uuid.NewString()
	first, err := store.InsertPayout(context.Background(), PayoutRecord{
		ID: uuid.NewString(), IdempotencyKey: idemKey, PartnerID: "telebirr",
		TransferID: "t2", RecipientRef: "+251900000000", AmountMinorUnits: 250000, Currency: "ETB",
		Status: "PAID", Simulated: true,
	})
	if err != nil {
		t.Fatalf("first InsertPayout() error = %v", err)
	}

	second, err := store.InsertPayout(context.Background(), PayoutRecord{
		ID: uuid.NewString(), IdempotencyKey: idemKey, PartnerID: "telebirr",
		TransferID: "t2", RecipientRef: "+251900000000", AmountMinorUnits: 250000, Currency: "ETB",
		Status: "PAID", Simulated: true,
	})
	if err != nil {
		t.Fatalf("retried InsertPayout() error = %v", err)
	}

	if first.ID != second.ID {
		t.Fatalf("retried InsertPayout() returned a different record (ID %s vs %s) — idempotency is broken", second.ID, first.ID)
	}
}

func TestTransactionsStore_InsertPayout_KeyReuseWithChangedRecipientIsRejected(t *testing.T) {
	pool := testPool(t)
	store := NewTransactionsStore(pool)
	key := uuid.NewString()
	base := PayoutRecord{ID: uuid.NewString(), IdempotencyKey: key, PartnerID: "telebirr", TransferID: "t-payout-conflict", RecipientRef: "+251900000000", AmountMinorUnits: 250000, Currency: "ETB", Status: "PENDING", Simulated: true}
	if _, err := store.InsertPayout(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	base.ID = uuid.NewString()
	base.RecipientRef = "+251911111111"
	if _, err := store.InsertPayout(context.Background(), base); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed-recipient retry error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestRegistryStore_ListAndClearScenario(t *testing.T) {
	ctx := context.Background()
	store := NewRegistryStore(testPool(t))
	partner := "p-" + uuid.NewString()[:8]

	live, expired := uuid.NewString(), uuid.NewString()
	if err := store.SetScenario(ctx, live, "PAYOUT", partner, "*", "DOWN", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SetScenario(ctx, expired, "PAYOUT", partner, "*", "DOWN", time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	count := func() int {
		all, err := store.ListActiveScenarios(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, o := range all {
			if o.PartnerID == partner {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatal("only the unexpired override may be listed")
	}
	if ok, err := store.ClearScenario(ctx, expired); err != nil || ok {
		t.Fatalf("clearing an expired override = %v, %v; want false", ok, err)
	}
	if ok, err := store.ClearScenario(ctx, live); err != nil || !ok {
		t.Fatalf("ClearScenario() = %v, %v", ok, err)
	}
	if _, found, _ := store.ActiveScenario(ctx, "PAYOUT", partner, "x"); found || count() != 0 {
		t.Fatal("cleared override must stop applying immediately")
	}
}
