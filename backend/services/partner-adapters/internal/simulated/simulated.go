// Package simulated implements simulated partner adapters: realistic
// latency, a baseline failure rate, and support for the ops control
// panel forcing a named scenario (see backend/services/partner-adapters
// internal/registry). These are the only implementations that exist
// today — every partner defaults to simulated until a real contract
// and sandbox credentials exist, per
// docs/architecture/ARCHITECTURE.md "Adapter/simulator pattern".
package simulated

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// Named scenarios the ops control panel (GitHub issue #10) can force
// via a scenario_overrides row. Unrecognized scenario strings are
// treated as ScenarioDown, so a typo in the control panel fails safe
// (partner appears down) rather than silently succeeding.
const (
	ScenarioDown     = "DOWN"     // immediate failure: partner unreachable
	ScenarioDeclined = "DECLINED" // business decline, e.g. insufficient funds
	ScenarioDelayed  = "DELAYED"  // extra latency, then succeeds
)

// LatencyProfile bounds a simulated adapter's response time.
type LatencyProfile struct {
	Min time.Duration
	Max time.Duration
}

// DefaultLatency approximates a realistic partner response time for
// local dev/demo purposes — see ARCHITECTURE.md "Simulator
// implementation shape".
var DefaultLatency = LatencyProfile{Min: 200 * time.Millisecond, Max: 1500 * time.Millisecond}

// delayedLatencyMultiplier stretches DefaultLatency when
// ScenarioDelayed is forced.
const delayedLatencyMultiplier = 6

// BaselineFailureRate is the chance (0-1) a simulated call fails even
// with no forced scenario active — real partners are not 100%
// reliable, and a simulator that always succeeds would hide bugs in
// the caller's failure handling.
const BaselineFailureRate = 0.02

// ErrPartnerUnreachable and ErrDeclined are the sentinel errors
// simulated adapters return; the gRPC server layer maps them to
// stable failure_reason codes on the wire.
var (
	ErrPartnerUnreachable = errors.New("simulated: partner unreachable")
	ErrDeclined           = errors.New("simulated: declined")
)

func baselineRate(disabled bool) float64 {
	if disabled {
		return 0
	}
	return BaselineFailureRate
}

// resolveOutcomeRate runs the shared "should this call fail, and how long
// should it take" logic every simulated adapter uses: check for a forced
// scenario first, fall back to failureRate (the baseline random failure;
// 0 disables it), and always simulate latency before returning
// (respecting context cancellation).
func resolveOutcomeRate(ctx context.Context, resolver registry.Store, capability, partnerID, targetRef string, latency LatencyProfile, failureRate float64) error {
	scenario, forced, err := resolver.ActiveScenario(ctx, capability, partnerID, targetRef)
	if err != nil {
		return err
	}

	sleepFor := randomDuration(latency)

	if forced {
		switch scenario {
		case ScenarioDelayed:
			sleepFor *= delayedLatencyMultiplier
		case ScenarioDeclined:
			if err := sleepCtx(ctx, sleepFor); err != nil {
				return err
			}
			return ErrDeclined
		default: // ScenarioDown, or an unrecognized value — fail safe.
			if err := sleepCtx(ctx, sleepFor); err != nil {
				return err
			}
			return ErrPartnerUnreachable
		}
	}

	if err := sleepCtx(ctx, sleepFor); err != nil {
		return err
	}

	if !forced && rand.Float64() < failureRate { // #nosec G404 -- simulator, not a security-relevant RNG use
		return ErrPartnerUnreachable
	}

	return nil
}

func randomDuration(p LatencyProfile) time.Duration {
	if p.Max <= p.Min {
		return p.Min
	}
	span := p.Max - p.Min
	return p.Min + time.Duration(rand.Int64N(int64(span))) // #nosec G404 -- simulator, not a security-relevant RNG use
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// PayInAdapter is a simulated adapters.PayInAdapter.
type PayInAdapter struct {
	Registry registry.Store
	Latency  LatencyProfile
	// NoBaselineFailures turns off the random BaselineFailureRate, so only
	// a forced scenario can fail a call. For tests that must be deterministic.
	NoBaselineFailures bool
}

// NewPayInAdapter returns a PayInAdapter with DefaultLatency.
func NewPayInAdapter(store registry.Store) *PayInAdapter {
	return &PayInAdapter{Registry: store, Latency: DefaultLatency}
}

var _ adapters.PayInAdapter = (*PayInAdapter)(nil)

// InitiatePayIn simulates collecting funds from the sender.
func (a *PayInAdapter) InitiatePayIn(ctx context.Context, req adapters.PayInRequest) (adapters.PayInResult, error) {
	err := resolveOutcomeRate(ctx, a.Registry, registry.CapabilityPayIn, req.PartnerID, req.TransferID, a.Latency, baselineRate(a.NoBaselineFailures))

	// A real partner would hand back their own transaction reference; a
	// simulated one mints an equivalent-shaped ID.
	result := adapters.PayInResult{PayInID: uuid.NewString(), Simulated: true}
	switch {
	case err == nil:
		result.Status = adapters.PayInStatusSettled
		return result, nil
	case errors.Is(err, ErrDeclined), errors.Is(err, ErrPartnerUnreachable):
		result.Status = adapters.PayInStatusFailed
		return result, err
	default:
		return adapters.PayInResult{}, err // context cancellation or a registry lookup failure
	}
}

// GetPayInStatus is not meaningful on the simulated adapter itself —
// InitiatePayIn already resolves synchronously to a terminal status.
// The gRPC server layer persists that result and serves GetStatus
// calls from its own record, not by calling back into the adapter.
func (a *PayInAdapter) GetPayInStatus(_ context.Context, _ string) (adapters.PayInStatus, error) {
	return "", errors.New("simulated: GetPayInStatus is served from persisted records, not the adapter")
}

// PayoutAdapter is a simulated adapters.PayoutAdapter.
type PayoutAdapter struct {
	Registry registry.Store
	Latency  LatencyProfile
	// NoBaselineFailures: see PayInAdapter.
	NoBaselineFailures bool
}

// NewPayoutAdapter returns a PayoutAdapter with DefaultLatency.
func NewPayoutAdapter(store registry.Store) *PayoutAdapter {
	return &PayoutAdapter{Registry: store, Latency: DefaultLatency}
}

var _ adapters.PayoutAdapter = (*PayoutAdapter)(nil)

// InitiatePayout simulates delivering funds to the recipient.
func (a *PayoutAdapter) InitiatePayout(ctx context.Context, req adapters.PayoutRequest) (adapters.PayoutResult, error) {
	// A partner refuses a transfer that arrives without the information
	// the regulation says must travel with it, before anything else.
	if err := checkTravel(req); err != nil {
		return adapters.PayoutResult{PayoutID: uuid.NewString(), Status: adapters.PayoutStatusFailed, Simulated: true, FailureCode: adapters.FailureMissingInformation}, err
	}
	err := resolveOutcomeRate(ctx, a.Registry, registry.CapabilityPayout, req.PartnerID, req.RecipientRef, a.Latency, baselineRate(a.NoBaselineFailures))

	result := adapters.PayoutResult{PayoutID: uuid.NewString(), Simulated: true}
	switch {
	case err == nil:
		result.Status = adapters.PayoutStatusPaid
		return result, nil
	case errors.Is(err, ErrDeclined), errors.Is(err, ErrPartnerUnreachable):
		result.Status = adapters.PayoutStatusFailed
		return result, err
	default:
		return adapters.PayoutResult{}, err
	}
}

// ErrMissingInformation means the payout lacks payer or payee information the
// partner requires (EU TFR 2023/1113). The message names fields, never values.
var ErrMissingInformation = errors.New("simulated: payer or payee information missing")

func checkTravel(req adapters.PayoutRequest) error {
	if req.Travel == nil || req.Band == 0 {
		return ErrMissingInformation
	}
	if m := tfr.Missing(req.Band, *req.Travel); len(m) > 0 {
		return fmt.Errorf("%w: %s", ErrMissingInformation, strings.Join(m, ", "))
	}
	return nil
}

// GetPayoutStatus is not meaningful on the simulated adapter itself —
// see PayInAdapter.GetPayInStatus's doc comment for why.
func (a *PayoutAdapter) GetPayoutStatus(_ context.Context, _ string) (adapters.PayoutStatus, error) {
	return "", errors.New("simulated: GetPayoutStatus is served from persisted records, not the adapter")
}
