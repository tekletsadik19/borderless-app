package simulated

import (
	"context"
	"errors"
	"testing"

	"github.com/borderless/backend/libs/adapters"
)

func newTestYield(store *fakeStore) *YieldAdapter {
	a := NewYieldAdapter(store)
	a.Latency = fastLatency
	a.FailureRate = 0 // deterministic: the baseline random failure is not under test
	return a
}

func eur(minor int64) adapters.Money { return adapters.Money{AmountMinorUnits: minor, Currency: "EUR"} }

func TestYieldAdapter_DepositThenRedeem_BalancesToZero(t *testing.T) {
	a := newTestYield(&fakeStore{})
	ctx := context.Background()

	dep, err := a.Deposit(ctx, adapters.YieldRequest{IdempotencyKey: "k1", PartnerID: "sim_yield", Amount: eur(20000)})
	if err != nil || dep.Status != adapters.YieldStatusSettled || !dep.Simulated {
		t.Fatalf("Deposit() = %+v, %v; want settled simulated", dep, err)
	}
	bal, _ := a.GetBalance(ctx, "sim_yield", "EUR")
	if bal.AmountMinorUnits != 20000 {
		t.Fatalf("balance after deposit = %d, want 20000", bal.AmountMinorUnits)
	}

	if _, err := a.Redeem(ctx, adapters.YieldRequest{IdempotencyKey: "k2", PartnerID: "sim_yield", Amount: eur(20000)}); err != nil {
		t.Fatalf("Redeem() error = %v", err)
	}
	bal, _ = a.GetBalance(ctx, "sim_yield", "EUR")
	if bal.AmountMinorUnits != 0 {
		t.Fatalf("balance after redeem = %d, want 0", bal.AmountMinorUnits)
	}
}

func TestYieldAdapter_RepeatedIdempotencyKey_MovesOnce(t *testing.T) {
	a := newTestYield(&fakeStore{})
	ctx := context.Background()
	req := adapters.YieldRequest{IdempotencyKey: "same", PartnerID: "sim_yield", Amount: eur(5000)}

	first, _ := a.Deposit(ctx, req)
	second, _ := a.Deposit(ctx, req)
	if first.YieldID != second.YieldID {
		t.Fatalf("retry returned a new YieldID: %q vs %q", first.YieldID, second.YieldID)
	}
	bal, _ := a.GetBalance(ctx, "sim_yield", "EUR")
	if bal.AmountMinorUnits != 5000 {
		t.Fatalf("balance = %d, want 5000 (deposited once)", bal.AmountMinorUnits)
	}
}

func TestYieldAdapter_RedeemMoreThanBalance_Declined(t *testing.T) {
	a := newTestYield(&fakeStore{})
	_, err := a.Redeem(context.Background(), adapters.YieldRequest{IdempotencyKey: "r", PartnerID: "sim_yield", Amount: eur(100)})
	if !errors.Is(err, ErrDeclined) {
		t.Fatalf("Redeem() error = %v, want ErrDeclined", err)
	}
}

func TestYieldAdapter_ScenarioDown_FailsAndLeavesBalance(t *testing.T) {
	a := newTestYield(&fakeStore{scenario: ScenarioDown, found: true})
	res, err := a.Deposit(context.Background(), adapters.YieldRequest{IdempotencyKey: "d", PartnerID: "sim_yield", Amount: eur(100)})
	if !errors.Is(err, ErrPartnerUnreachable) || res.Status != adapters.YieldStatusFailed {
		t.Fatalf("Deposit() = %+v, %v; want failed + ErrPartnerUnreachable", res, err)
	}
	bal, _ := a.GetBalance(context.Background(), "sim_yield", "EUR")
	if bal.AmountMinorUnits != 0 {
		t.Fatalf("balance = %d, want 0 after a failed deposit", bal.AmountMinorUnits)
	}
}

func TestYieldAdapter_NonPositiveAmount_Rejected(t *testing.T) {
	a := newTestYield(&fakeStore{})
	if _, err := a.Deposit(context.Background(), adapters.YieldRequest{PartnerID: "sim_yield", Amount: eur(0)}); err == nil {
		t.Fatal("Deposit(0) error = nil, want an error")
	}
}

func TestYieldAdapter_GetRate_IsVariableQuote(t *testing.T) {
	a := newTestYield(&fakeStore{})
	rate, err := a.GetRate(context.Background(), "sim_yield", "EUR")
	if err != nil {
		t.Fatalf("GetRate() error = %v", err)
	}
	if rate.AnnualBasisPoints != DefaultYieldRateBps || !rate.Simulated || rate.AsOfUnix == 0 {
		t.Fatalf("GetRate() = %+v, want default simulated rate with a timestamp", rate)
	}
}
