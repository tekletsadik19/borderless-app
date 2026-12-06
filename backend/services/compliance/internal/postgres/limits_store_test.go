package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/limits"
)

func TestLimitsStore_SpentCountsEachTransferOnceAndSkipsTheCurrentOne(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	checks, store := NewStore(pool), NewLimitsStore(pool)
	user := "user-" + uuid.NewString()
	eur := func(n int64) compliance.Money { return compliance.Money{AmountMinorUnits: n, Currency: "EUR"} }

	// a retried check of the same transfer must count once
	t1, t2, now := "t-"+uuid.NewString(), "t-"+uuid.NewString(), time.Now()
	for _, rec := range []struct {
		id string
		m  compliance.Money
	}{{t1, eur(10_000)}, {t1, eur(10_000)}, {t2, eur(5_000)}, {"t-" + uuid.NewString(), compliance.Money{AmountMinorUnits: 99, Currency: "USD"}}} {
		if err := checks.RecordCheck(ctx, rec.id, user, rec.m, compliance.OutcomeApproved); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.SpentSince(ctx, user, "EUR", "none", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Day != 15_000 || got.Month != 15_000 {
		t.Fatalf("spent = %+v", got)
	}
	got, _ = store.SpentSince(ctx, user, "EUR", t1, now)
	if got.Day != 5_000 {
		t.Fatalf("spent excluding t1 = %+v", got)
	}
	// two days on: out of the daily window, still in the monthly one
	got, _ = store.SpentSince(ctx, user, "EUR", "none", now.Add(48*time.Hour))
	if got.Day != 0 || got.Month != 15_000 {
		t.Fatalf("two days later = %+v", got)
	}
}

func TestLimitsStore_TierDefaultsToStandardAndLatestWins(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	store := NewLimitsStore(pool)
	user := "user-" + uuid.NewString()

	if tier, err := store.TierOf(ctx, user); err != nil || tier != limits.TierStandard {
		t.Fatalf("default = %q, %v", tier, err)
	}
	if err := store.SetTier(ctx, user, limits.TierEnhanced, "officer-1", "source of funds seen", ""); err != nil {
		t.Fatal(err)
	}
	if tier, _ := store.TierOf(ctx, user); tier != limits.TierEnhanced {
		t.Fatalf("tier = %q", tier)
	}
	if err := store.SetTier(ctx, user, limits.TierStandard, "officer-2", "review", ""); err != nil {
		t.Fatal(err)
	}
	if tier, _ := store.TierOf(ctx, user); tier != limits.TierStandard {
		t.Fatalf("tier after downgrade = %q", tier)
	}
	if _, err := pool.Exec(ctx, `UPDATE account_tier_changes SET tier = 'ENHANCED' WHERE user_id = $1`, user); err == nil {
		t.Fatal("tier history must be append-only")
	}
	if err := store.SetTier(ctx, user, limits.Tier("GOLD"), "x", "y", ""); err == nil {
		t.Fatal("unknown tier accepted")
	}
}

// The same approval applied twice is one change, and a retry after a later
// change does not undo it.
func TestLimitsStore_SetTierIsIdempotentOnTheRequest(t *testing.T) {
	ctx := context.Background()
	store := NewLimitsStore(testPool(t))
	user, req := "user-"+uuid.NewString(), "approval-"+uuid.NewString()

	if err := store.SetTier(ctx, user, limits.TierEnhanced, "checker", "approved", req); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTier(ctx, user, limits.TierStandard, "other", "later change", ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTier(ctx, user, limits.TierEnhanced, "checker", "approved", req); err != nil { // the retry
		t.Fatal(err)
	}
	if tier, _ := store.TierOf(ctx, user); tier != limits.TierStandard {
		t.Fatalf("a retried approval undid a later change: tier = %s", tier)
	}
}
