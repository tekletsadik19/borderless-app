package simulated

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// DefaultYieldRateBps is the placeholder annual rate (3.00%) the
// simulated yield partner quotes. It is not a real product rate.
const DefaultYieldRateBps = 300

// YieldAdapter is a simulated adapters.YieldAdapter. It keeps partner
// balances in memory, per (partner, currency), so Deposit, Redeem and
// GetBalance agree with each other within one process.
type YieldAdapter struct {
	Registry registry.Store
	Latency  LatencyProfile
	RateBps  int32
	// FailureRate is the baseline chance (0-1) a call fails with no
	// scenario forced; NewYieldAdapter sets BaselineFailureRate.
	FailureRate float64
	Now         func() time.Time

	mu       sync.Mutex
	balances map[string]int64
	results  map[string]adapters.YieldResult
}

// NewYieldAdapter returns a YieldAdapter with DefaultLatency and
// DefaultYieldRateBps.
func NewYieldAdapter(store registry.Store) *YieldAdapter {
	return &YieldAdapter{Registry: store, Latency: DefaultLatency, RateBps: DefaultYieldRateBps, FailureRate: BaselineFailureRate, Now: time.Now}
}

var _ adapters.YieldAdapter = (*YieldAdapter)(nil)

func balanceKey(partnerID, currency string) string { return partnerID + "|" + currency }

// Deposit simulates moving funds into the yield partner.
func (a *YieldAdapter) Deposit(ctx context.Context, req adapters.YieldRequest) (adapters.YieldResult, error) {
	return a.move(ctx, req, 1)
}

// Redeem simulates moving funds out of the yield partner. Redeeming
// more than the partner-side balance is declined.
func (a *YieldAdapter) Redeem(ctx context.Context, req adapters.YieldRequest) (adapters.YieldResult, error) {
	return a.move(ctx, req, -1)
}

// move applies a signed amount, replaying the original result for a
// repeated idempotency key so a retry never moves money twice.
func (a *YieldAdapter) move(ctx context.Context, req adapters.YieldRequest, sign int64) (adapters.YieldResult, error) {
	if req.Amount.AmountMinorUnits <= 0 {
		return adapters.YieldResult{}, errors.New("simulated: amount must be positive")
	}

	a.mu.Lock()
	if prev, ok := a.results[req.IdempotencyKey]; ok && req.IdempotencyKey != "" {
		a.mu.Unlock()
		return prev, nil
	}
	a.mu.Unlock()

	err := resolveOutcomeRate(ctx, a.Registry, registry.CapabilityYield, req.PartnerID, req.IdempotencyKey, a.Latency, a.FailureRate)
	result := adapters.YieldResult{YieldID: uuid.NewString(), Simulated: true}

	switch {
	case err == nil:
	case errors.Is(err, ErrDeclined), errors.Is(err, ErrPartnerUnreachable):
		result.Status = adapters.YieldStatusFailed
		return result, err
	default:
		return adapters.YieldResult{}, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.balances == nil {
		a.balances = map[string]int64{}
		a.results = map[string]adapters.YieldResult{}
	}
	key := balanceKey(req.PartnerID, req.Amount.Currency)
	if sign < 0 && a.balances[key] < req.Amount.AmountMinorUnits {
		result.Status = adapters.YieldStatusFailed
		return result, ErrDeclined
	}
	a.balances[key] += sign * req.Amount.AmountMinorUnits
	result.Status = adapters.YieldStatusSettled
	if req.IdempotencyKey != "" {
		a.results[req.IdempotencyKey] = result
	}
	return result, nil
}

// GetBalance returns the simulated partner-side balance.
func (a *YieldAdapter) GetBalance(_ context.Context, partnerID, currency string) (adapters.Money, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return adapters.Money{AmountMinorUnits: a.balances[balanceKey(partnerID, currency)], Currency: currency}, nil
}

// GetRate returns the simulated variable rate.
func (a *YieldAdapter) GetRate(ctx context.Context, partnerID, currency string) (adapters.YieldRate, error) {
	if err := resolveOutcomeRate(ctx, a.Registry, registry.CapabilityYield, partnerID, currency, a.Latency, a.FailureRate); err != nil {
		return adapters.YieldRate{}, err
	}
	now := a.Now
	if now == nil {
		now = time.Now
	}
	return adapters.YieldRate{AnnualBasisPoints: a.RateBps, Currency: currency, AsOfUnix: now().Unix(), Simulated: true}, nil
}
