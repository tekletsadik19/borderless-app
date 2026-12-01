package server

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	savingsv1 "github.com/borderless/backend/gen/go/savings/v1"
	"github.com/borderless/backend/services/savings/internal/savings"
)

func withUser(id string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", id))
}

func eur(minor int64) *commonv1.Money { return &commonv1.Money{CurrencyCode: "EUR", MinorUnits: minor} }

// The domain is exercised in internal/savings; these tests cover only
// what the transport layer adds: identity, pots, and error mapping.
// A nil Service is safe because none of these paths reach it.
func TestUserID(t *testing.T) {
	s := New(nil, false)
	if _, err := s.GetSavings(context.Background(), &savingsv1.GetSavingsRequest{CurrencyCode: "EUR"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no user, demo off: code = %v, want Unauthenticated", status.Code(err))
	}

	demo := New(nil, true)
	got, err := demo.userID(context.Background())
	if err != nil || got != DemoUserID {
		t.Fatalf("no user, demo on: %q, %v; want %q", got, err, DemoUserID)
	}
	got, _ = demo.userID(withUser("u-42"))
	if got != "u-42" {
		t.Fatalf("explicit user = %q, want u-42", got)
	}
}

func TestPotRequests_AreUnimplemented(t *testing.T) {
	s := New(nil, false)
	ctx := withUser("u1")

	if _, err := s.GetSavings(ctx, &savingsv1.GetSavingsRequest{PotId: "p", CurrencyCode: "EUR"}); status.Code(err) != codes.Unimplemented {
		t.Errorf("GetSavings(pot) code = %v", status.Code(err))
	}
	if _, err := s.MoveToSavings(ctx, &savingsv1.MoveToSavingsRequest{PotId: "p", IdempotencyKey: "k", Amount: eur(1)}); status.Code(err) != codes.Unimplemented {
		t.Errorf("MoveToSavings(pot) code = %v", status.Code(err))
	}
	if _, err := s.WithdrawFromSavings(ctx, &savingsv1.WithdrawFromSavingsRequest{PotId: "p", IdempotencyKey: "k", Amount: eur(1)}); status.Code(err) != codes.Unimplemented {
		t.Errorf("WithdrawFromSavings(pot) code = %v", status.Code(err))
	}
	if _, err := s.SetPotYield(ctx, &savingsv1.SetPotYieldRequest{PotId: "p", Enabled: true}); status.Code(err) != codes.Unimplemented {
		t.Errorf("SetPotYield code = %v", status.Code(err))
	}
}

func TestMapErr(t *testing.T) {
	cases := []struct {
		err  error
		want codes.Code
	}{
		{savings.ErrInvalidAmount, codes.InvalidArgument},
		{savings.ErrUnsupportedCurrency, codes.InvalidArgument},
		{savings.ErrMissingKey, codes.InvalidArgument},
		{savings.ErrKeyReusedWithChanges, codes.AlreadyExists},
		{errors.New("ledger down"), codes.Unavailable},
	}
	for _, c := range cases {
		if got := status.Code(mapErr(c.err)); got != c.want {
			t.Errorf("mapErr(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestMapErr_DoesNotLeakInternalDetail(t *testing.T) {
	msg := status.Convert(mapErr(errors.New("dial tcp 10.0.3.7:5432: refused"))).Message()
	if msg == "" || msg == "dial tcp 10.0.3.7:5432: refused" {
		t.Fatalf("message %q leaks the internal error", msg)
	}
}
