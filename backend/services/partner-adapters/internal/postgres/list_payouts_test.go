package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTransactionsStore_ListPayouts_OnePartnersWindow(t *testing.T) {
	store := NewTransactionsStore(testPool(t))
	ctx := context.Background()
	partner := "recon-" + uuid.NewString()[:8]
	start := time.Now().UTC().Add(-time.Minute)
	for i, p := range []string{partner, partner, "someone-else"} {
		if _, err := store.InsertPayout(ctx, PayoutRecord{
			ID: uuid.NewString(), IdempotencyKey: uuid.NewString(), PartnerID: p, TransferID: "t" + string(rune('0'+i)),
			RecipientRef: "911223344", AmountMinorUnits: int64(1000 * (i + 1)), Currency: "ETB", Status: "PAID", Simulated: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.ListPayouts(ctx, partner, start, time.Now().UTC().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].TransferID != "t0" || got[1].AmountMinorUnits != 2000 || got[0].CreatedAt.IsZero() {
		t.Fatalf("got %+v", got)
	}
	if none, _ := store.ListPayouts(ctx, partner, start.Add(-time.Hour), start); len(none) != 0 {
		t.Fatalf("outside the window: %+v", none)
	}
}
