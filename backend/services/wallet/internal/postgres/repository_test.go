// Integration tests against a real Postgres. Skipped unless
// WALLET_TEST_DATABASE_URL is set.
package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/wallet/internal/wallet"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WALLET_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WALLET_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestRepository_InsertFindList(t *testing.T) {
	ctx := context.Background()
	repo := NewRepository(testPool(t))
	user := uuid.NewString()
	at := time.Now().UTC().Truncate(time.Millisecond)

	topUp := wallet.Entry{UserID: user, Reference: "r1", Kind: wallet.KindTopUp, Method: wallet.MethodCard, Money: wallet.Money{Currency: "EUR", AmountMinorUnits: 5000}, CreatedAt: at}
	debit := wallet.Entry{UserID: user, Reference: "r2", Kind: wallet.KindDebit, Money: wallet.Money{Currency: "EUR", AmountMinorUnits: 100}, CreatedAt: at.Add(time.Second)}
	conv := wallet.Entry{UserID: user, Reference: "r3", Kind: wallet.KindConversion, Money: wallet.Money{Currency: "EUR", AmountMinorUnits: 1000},
		Counter: wallet.Money{Currency: "USD", AmountMinorUnits: 1156}, CreatedAt: at.Add(2 * time.Second)}
	for _, e := range []wallet.Entry{topUp, debit, conv} {
		if err := repo.Insert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	// A retry with the same reference is left alone, even with other values.
	changed := topUp
	changed.Money.AmountMinorUnits = 9
	if err := repo.Insert(ctx, changed); err != nil {
		t.Fatal(err)
	}
	got, found, err := repo.Find(ctx, user, "r1")
	if err != nil || !found || got.Money.AmountMinorUnits != 5000 || got.Method != wallet.MethodCard {
		t.Fatalf("Find = %+v, %v, %v; the original row must survive a retried insert", got, found, err)
	}
	if _, found, _ := repo.Find(ctx, user, "nope"); found {
		t.Fatal("found a row that does not exist")
	}

	list, err := repo.List(ctx, user, 50)
	if err != nil || len(list) != 2 || list[0].Reference != "r3" || list[1].Reference != "r1" {
		t.Fatalf("List = %+v, %v; want conversion then top-up (debits are hidden)", list, err)
	}
	if list[0].Counter != (wallet.Money{Currency: "USD", AmountMinorUnits: 1156}) {
		t.Fatalf("conversion lost its counter amount: %+v", list[0])
	}

	// Another user sees none of it.
	if other, _ := repo.List(ctx, uuid.NewString(), 50); len(other) != 0 {
		t.Fatalf("another user sees %d rows", len(other))
	}
}
