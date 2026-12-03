package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/ledger/internal/ledger"
)

func TestRepository_ListEntries_PagesOneAccountsWindowOldestFirst(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	partner := uuid.NewString()
	payout, err := repo.EnsureAccount(ctx, ledger.Account{ID: uuid.NewString(), OwnerType: "partner", OwnerID: partner, Currency: "ETB", AccountType: "settlement"})
	if err != nil {
		t.Fatal(err)
	}
	fx, err := repo.EnsureAccount(ctx, ledger.Account{ID: uuid.NewString(), OwnerType: "internal", OwnerID: uuid.NewString(), Currency: "ETB", AccountType: "suspense"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Add(-time.Minute)
	const n = 5
	for i := range n {
		tx := uuid.NewString()
		if err := repo.PostEntries(ctx, []ledger.Entry{
			{ID: uuid.NewString(), TransactionID: tx, AccountID: fx, AmountMinorUnits: int64(100 * (i + 1)), Currency: "ETB", Direction: ledger.Debit, IdempotencyKey: tx + ":d"},
			{ID: uuid.NewString(), TransactionID: tx, AccountID: payout, AmountMinorUnits: int64(100 * (i + 1)), Currency: "ETB", Direction: ledger.Credit, IdempotencyKey: tx + ":c"},
		}); err != nil {
			t.Fatal(err)
		}
	}

	var got []EntryRecord
	token := ""
	for pages := 0; ; pages++ {
		page, next, err := repo.ListEntries(ctx, EntryFilter{
			OwnerType: "partner", OwnerID: partner, Currency: "ETB", AccountType: "settlement",
			From: start, To: time.Now().UTC().Add(time.Minute), PageToken: token, PageSize: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page...)
		if next == "" {
			break
		}
		if pages > n {
			t.Fatal("pagination never ended")
		}
		token = next
	}
	if len(got) != n {
		t.Fatalf("got %d entries, want %d (only the payout account's)", len(got), n)
	}
	for i, e := range got {
		if e.Direction != "credit" || e.Amount != int64(100*(i+1)) {
			t.Fatalf("entry %d = %+v (want oldest first, credits only)", i, e)
		}
	}

	none, _, err := repo.ListEntries(ctx, EntryFilter{OwnerType: "partner", OwnerID: partner, Currency: "ETB", AccountType: "settlement",
		From: start.Add(-time.Hour), To: start})
	if err != nil || len(none) != 0 {
		t.Fatalf("outside the window: %v, %v", none, err)
	}
	if _, _, err := repo.ListEntries(ctx, EntryFilter{OwnerType: "partner", OwnerID: partner, Currency: "ETB", AccountType: "settlement",
		From: start, To: time.Now().UTC(), PageToken: "garbage"}); err == nil {
		t.Fatal("bad token accepted")
	}
}
