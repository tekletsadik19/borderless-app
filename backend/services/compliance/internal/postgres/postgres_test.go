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

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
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

	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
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

// A cleared hold keeps both facts — the hold as it was raised and the
// one decision that released it — and Postgres itself refuses to
// rewrite either (migration 0002).
func TestStore_HoldsAndDecisions_AreAppendOnlyInTheDatabase(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	store := NewStore(pool)

	h := compliance.Hold{
		ID:               uuid.NewString(),
		TransferID:       "t7",
		UserID:           "user-" + uuid.NewString(),
		Outcome:          compliance.OutcomeHeld,
		Reason:           "test reason",
		CreatedAt:        time.Now().UTC().Truncate(time.Microsecond),
		EstimatedClearBy: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond),
	}
	if err := store.CreateHold(ctx, h); err != nil {
		t.Fatalf("CreateHold() error = %v", err)
	}
	if err := store.RecordCheck(ctx, h.TransferID, h.UserID, compliance.Money{AmountMinorUnits: 100, Currency: "EUR"}, compliance.OutcomeHeld); err != nil {
		t.Fatalf("RecordCheck() error = %v", err)
	}
	clearedAt := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := store.ClearHold(ctx, h.ID, "ops-alice", clearedAt); err != nil {
		t.Fatalf("ClearHold() error = %v", err)
	}

	for name, stmt := range map[string]string{
		"UPDATE hold_decisions":    `UPDATE hold_decisions SET decided_by = 'someone-else' WHERE hold_id = '` + h.ID + `'`,
		"DELETE hold_decisions":    `DELETE FROM hold_decisions WHERE hold_id = '` + h.ID + `'`,
		"TRUNCATE hold_decisions":  `TRUNCATE hold_decisions`,
		"UPDATE holds":             `UPDATE holds SET reason = 'rewritten' WHERE id = '` + h.ID + `'`,
		"DELETE transfer_checks":   `DELETE FROM transfer_checks WHERE user_id = '` + h.UserID + `'`,
		"TRUNCATE transfer_checks": `TRUNCATE transfer_checks`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("%s succeeded, want it rejected as append-only", name)
		}
	}

	got, found, err := store.GetHold(ctx, h.ID)
	if err != nil || !found {
		t.Fatalf("GetHold() = found %v, %v", found, err)
	}
	if got.Outcome != compliance.OutcomeApproved || got.ClearedBy != "ops-alice" || got.Reason != h.Reason {
		t.Fatalf("GetHold() = %+v, want APPROVED by ops-alice with the original reason", got)
	}
	if got.ClearedAt == nil || !got.ClearedAt.Equal(clearedAt) {
		t.Fatalf("ClearedAt = %v, want %v", got.ClearedAt, clearedAt)
	}
}

func TestStore_ClearHold_UnknownHold_Rejected(t *testing.T) {
	store := NewStore(testPool(t))
	_, err := store.ClearHold(context.Background(), uuid.NewString(), "ops-alice", time.Now())
	if !errors.Is(err, compliance.ErrHoldNotClearable) {
		t.Fatalf("ClearHold() error = %v, want ErrHoldNotClearable", err)
	}
}

func TestStore_OpenHolds_ExcludesDecided(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	user := "user-" + uuid.NewString()
	base := time.Now().UTC().Truncate(time.Microsecond)
	var ids []string
	for i := range 3 {
		h := compliance.Hold{ID: uuid.NewString(), TransferID: "t", UserID: user, Reason: "r",
			CreatedAt: base.Add(time.Duration(i) * time.Second), EstimatedClearBy: base.Add(time.Hour)}
		if err := store.CreateHold(ctx, h); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, h.ID)
	}
	if _, err := store.ClearHold(ctx, ids[1], "officer", base); err != nil {
		t.Fatal(err)
	}
	open, err := store.OpenHolds(ctx, user, 10)
	if err != nil || len(open) != 2 || open[0].ID != ids[0] || open[1].ID != ids[2] || open[0].Outcome != compliance.OutcomeHeld {
		t.Fatalf("open holds, oldest first, without the cleared one: %+v %v", open, err)
	}
	if limited, _ := store.OpenHolds(ctx, user, 1); len(limited) != 1 {
		t.Fatalf("limit: %d", len(limited))
	}
	if all, _ := store.OpenHolds(ctx, "", 500); len(all) < 2 {
		t.Fatalf("unfiltered: %d", len(all))
	}
}
