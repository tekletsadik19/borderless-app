// Integration tests against a real Postgres. Skipped unless
// COMPLIANCE_TEST_DATABASE_URL is set — see this service's README.
package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/compliance/internal/compliance"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("COMPLIANCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("COMPLIANCE_TEST_DATABASE_URL not set — skipping Postgres integration test")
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

func TestStore_RecordCheck_ThenRecentStats(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	userID := "user-" + uuid.NewString()

	since := time.Now().Add(-time.Hour)
	if err := store.RecordCheck(context.Background(), "t1", userID, compliance.Money{AmountMinorUnits: 5000, Currency: "EUR"}, compliance.OutcomeApproved); err != nil {
		t.Fatalf("RecordCheck() error = %v", err)
	}
	if err := store.RecordCheck(context.Background(), "t2", userID, compliance.Money{AmountMinorUnits: 3000, Currency: "EUR"}, compliance.OutcomeHeld); err != nil {
		t.Fatalf("RecordCheck() error = %v", err)
	}

	stats, err := store.RecentStats(context.Background(), userID, since)
	if err != nil {
		t.Fatalf("RecentStats() error = %v", err)
	}
	if stats.Count != 2 {
		t.Fatalf("Count = %d, want 2 (both approved and held checks count toward velocity)", stats.Count)
	}
	if stats.TotalMinorUnits != 8000 {
		t.Fatalf("TotalMinorUnits = %d, want 8000", stats.TotalMinorUnits)
	}
}

func TestStore_RecentStats_ExcludesOldChecks(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	userID := "user-" + uuid.NewString()

	if err := store.RecordCheck(context.Background(), "t3", userID, compliance.Money{AmountMinorUnits: 5000, Currency: "EUR"}, compliance.OutcomeApproved); err != nil {
		t.Fatalf("RecordCheck() error = %v", err)
	}

	// "since" is in the future relative to the check just recorded, so
	// it must not be counted.
	stats, err := store.RecentStats(context.Background(), userID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("RecentStats() error = %v", err)
	}
	if stats.Count != 0 {
		t.Fatalf("Count = %d, want 0 for a window starting after the check", stats.Count)
	}
}

func TestStore_CreateHold_ThenGetHold(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)

	h := compliance.Hold{
		ID:               uuid.NewString(),
		TransferID:       "t4",
		UserID:           "user-" + uuid.NewString(),
		Outcome:          compliance.OutcomeHeld,
		Reason:           "test reason",
		CreatedAt:        time.Now().UTC().Truncate(time.Microsecond),
		EstimatedClearBy: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond),
	}
	if err := store.CreateHold(context.Background(), h); err != nil {
		t.Fatalf("CreateHold() error = %v", err)
	}

	got, found, err := store.GetHold(context.Background(), h.ID)
	if err != nil {
		t.Fatalf("GetHold() error = %v", err)
	}
	if !found {
		t.Fatal("GetHold() found = false, want true")
	}
	if got.Reason != h.Reason || got.Outcome != compliance.OutcomeHeld {
		t.Fatalf("GetHold() = %+v, want a round trip of %+v", got, h)
	}
}

func TestStore_ClearHold_MovesToApproved(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)

	h := compliance.Hold{
		ID:               uuid.NewString(),
		TransferID:       "t5",
		UserID:           "user-" + uuid.NewString(),
		Outcome:          compliance.OutcomeHeld,
		Reason:           "test reason",
		CreatedAt:        time.Now().UTC().Truncate(time.Microsecond),
		EstimatedClearBy: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond),
	}
	if err := store.CreateHold(context.Background(), h); err != nil {
		t.Fatalf("CreateHold() error = %v", err)
	}

	cleared, err := store.ClearHold(context.Background(), h.ID, "ops-alice", time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("ClearHold() error = %v", err)
	}
	if cleared.Outcome != compliance.OutcomeApproved {
		t.Fatalf("Outcome = %v, want Approved", cleared.Outcome)
	}
	if cleared.ClearedBy != "ops-alice" {
		t.Fatalf("ClearedBy = %q, want ops-alice", cleared.ClearedBy)
	}
}

func TestStore_ClearHold_AlreadyCleared_Rejected(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)

	h := compliance.Hold{
		ID:               uuid.NewString(),
		TransferID:       "t6",
		UserID:           "user-" + uuid.NewString(),
		Outcome:          compliance.OutcomeHeld,
		Reason:           "test reason",
		CreatedAt:        time.Now().UTC().Truncate(time.Microsecond),
		EstimatedClearBy: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond),
	}
	if err := store.CreateHold(context.Background(), h); err != nil {
		t.Fatalf("CreateHold() error = %v", err)
	}
	if _, err := store.ClearHold(context.Background(), h.ID, "ops-alice", time.Now()); err != nil {
		t.Fatalf("first ClearHold() error = %v", err)
	}

	_, err := store.ClearHold(context.Background(), h.ID, "ops-bob", time.Now())
	if !errors.Is(err, compliance.ErrHoldNotClearable) {
		t.Fatalf("second ClearHold() error = %v, want ErrHoldNotClearable", err)
	}
}
