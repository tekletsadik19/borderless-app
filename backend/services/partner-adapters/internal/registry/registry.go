// Package registry implements the adapter registry: resolving which
// mode a (capability, partner) pair runs in, and whether a forced
// scenario override is active for it. See
// docs/architecture/ARCHITECTURE.md "Adapter/simulator pattern".
package registry

import (
	"context"
	"errors"
	"fmt"

	"github.com/borderless/backend/libs/adapters"
)

// Capability names, matching the tables' capability column values.
const (
	CapabilityPayIn  = "PAYIN"
	CapabilityPayout = "PAYOUT"
	CapabilityYield  = "YIELD"
	CapabilityKYC    = "KYC"
)

// Store is the persistence boundary the Registry depends on — the
// Postgres implementation lives in this service's internal/postgres
// package. Depending on this interface, not a concrete database type,
// keeps Registry's resolution logic unit-testable without a database.
type Store interface {
	// GetMode returns the configured mode for (capability, partnerID),
	// or found=false if no row exists.
	GetMode(ctx context.Context, capability, partnerID string) (mode adapters.Mode, found bool, err error)

	// ActiveScenario returns the scenario forced for
	// (capability, partnerID, targetRef), or found=false if none is
	// active. A row with target_ref="*" matches any targetRef.
	ActiveScenario(ctx context.Context, capability, partnerID, targetRef string) (scenario string, found bool, err error)
}

// ErrSimulationNotAllowed is returned by Mode when a (capability,
// partner) pair resolves to SIMULATED, by default or by an explicit row,
// but simulation is disallowed (production). Callers must refuse the
// request; they must never fall through to a simulator.
var ErrSimulationNotAllowed = errors.New("registry: simulated partners are not allowed here")

// Registry resolves adapter mode and forced scenarios.
type Registry struct {
	store           Store
	allowSimulation bool
}

// New returns a Registry backed by the given Store, with simulation
// allowed (local development, staging).
func New(store Store) *Registry {
	return &Registry{store: store, allowSimulation: true}
}

// NewWithPolicy returns a Registry that refuses SIMULATED modes unless
// allowSimulation is true. Production runs with it false
// (PARTNER_SIMULATION_ALLOWED=false), so a partner with no LIVE_PROD row
// fails closed instead of being silently simulated.
func NewWithPolicy(store Store, allowSimulation bool) *Registry {
	return &Registry{store: store, allowSimulation: allowSimulation}
}

// SimulationAllowed reports whether simulated partners may serve requests.
func (r *Registry) SimulationAllowed() bool { return r.allowSimulation }

// Mode returns the mode configured for (capability, partnerID),
// defaulting to ModeSimulated when no row exists — the registry is
// safe-by-default: a partner only ever goes live because someone
// explicitly configured it, never by omission. When simulation is
// disallowed, a SIMULATED result is ErrSimulationNotAllowed instead.
func (r *Registry) Mode(ctx context.Context, capability, partnerID string) (adapters.Mode, error) {
	mode, found, err := r.store.GetMode(ctx, capability, partnerID)
	if err != nil {
		return "", fmt.Errorf("registry: get mode: %w", err)
	}
	if !found {
		mode = adapters.ModeSimulated
	}
	if mode == adapters.ModeSimulated && !r.allowSimulation {
		return "", fmt.Errorf("%w: %s/%s has no live registry row", ErrSimulationNotAllowed, capability, partnerID)
	}
	return mode, nil
}

// Scenario returns the scenario forced for
// (capability, partnerID, targetRef), if any. A scenario applies
// regardless of mode — forcing "telebirr down" should also affect a
// live sandbox call, not just the simulator.
func (r *Registry) Scenario(ctx context.Context, capability, partnerID, targetRef string) (string, bool, error) {
	scenario, found, err := r.store.ActiveScenario(ctx, capability, partnerID, targetRef)
	if err != nil {
		return "", false, fmt.Errorf("registry: get active scenario: %w", err)
	}
	return scenario, found, nil
}
