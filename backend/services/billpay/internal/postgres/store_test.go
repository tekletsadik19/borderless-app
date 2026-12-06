package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/billpay/internal/billpay"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("BILLPAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BILLPAY_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
}

func payment(user, key string) billpay.Payment {
	return billpay.Payment{ID: uuid.NewString(), UserID: user, Key: key, BillerID: "eeu", Reference: "123456", ConfirmedName: "Abebe K.",
		AmountETB: 150000, PayEUR: 1010, FeeEUR: 10, Rate: 150, Stage: billpay.Pending}
}

func TestStore_InsertIsIdempotentAndAdvanceMovesOnce(t *testing.T) {
	ctx := context.Background()
	s := &Store{Pool: testPool(t)}
	user := "user-" + uuid.NewString()
	p := payment(user, "k1")
	a, created, err := s.Insert(ctx, p)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	b, created, err := s.Insert(ctx, payment(user, "k1"))
	if err != nil || created || b.ID != a.ID {
		t.Fatalf("retry made a second payment: %v %v", created, err)
	}
	if ok, _ := s.Advance(ctx, a.ID, billpay.Pending, billpay.Held, billpay.Update{}); !ok {
		t.Fatal("first advance refused")
	}
	if ok, _ := s.Advance(ctx, a.ID, billpay.Pending, billpay.Held, billpay.Update{}); ok {
		t.Fatal("a second replica advanced the same step")
	}
	if ok, _ := s.Advance(ctx, a.ID, billpay.Held, billpay.Billed, billpay.Update{BillerTxn: "t1", VoucherCode: "BL-1"}); !ok {
		t.Fatal("advance to billed refused")
	}
	got, _ := s.Get(ctx, user, a.ID)
	if got.Stage != billpay.Billed || got.BillerTxn != "t1" || got.VoucherCode != "BL-1" {
		t.Fatalf("%+v", got)
	}
	if _, err := s.Get(ctx, "someone-else", a.ID); err != billpay.ErrNotFound {
		t.Fatalf("another user read the receipt: %v", err)
	}
}

func TestStore_ClaimOpenLeasesAndSkipsFinished(t *testing.T) {
	ctx := context.Background()
	s := &Store{Pool: testPool(t)}
	user := "user-" + uuid.NewString()
	open, _, _ := s.Insert(ctx, payment(user, "open"))
	done, _, _ := s.Insert(ctx, payment(user, "done"))
	_, _ = s.Advance(ctx, done.ID, billpay.Pending, billpay.Failed, billpay.Update{FailureReason: "X"})
	time.Sleep(10 * time.Millisecond)
	first, err := s.ClaimOpen(ctx, 0, time.Minute, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var sawOpen, sawDone bool
	for _, p := range first {
		sawOpen = sawOpen || p.ID == open.ID
		sawDone = sawDone || p.ID == done.ID
	}
	if !sawOpen || sawDone {
		t.Fatalf("open=%v finished=%v", sawOpen, sawDone)
	}
	second, _ := s.ClaimOpen(ctx, 0, time.Minute, 1000)
	for _, p := range second {
		if p.ID == open.ID {
			t.Fatal("a leased payment was claimed again")
		}
	}
}
