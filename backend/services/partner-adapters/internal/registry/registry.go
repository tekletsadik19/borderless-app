// Package registry implements the adapter registry: resolving which
// mode a (capability, partner) pair runs in, and whether a forced
// scenario override is active for it. See
// docs/architecture/ARCHITECTURE.md "Adapter/simulator pattern".
package registry

import (
	"context"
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

// Registry resolves adapter mode and forced scenarios.
type Registry struct {
	store Store
}

// New returns a Registry backed by the given Store.
func New(store Store) *Registry {
	return &Registry{store: store}
}

// Mode returns the mode configured for (capability, partnerID),
// defaulting to ModeSimulated when no row exists — the registry is
// safe-by-default: a partner only ever goes live because someone
// explicitly configured it, never by omission.
func (r *Registry) Mode(ctx context.Context, capability, partnerID string) (adapters.Mode, error) {
	mode, found, err := r.store.GetMode(ctx, capability, partnerID)
	if err != nil {
		return "", fmt.Errorf("registry: get mode: %w", err)
	}
	if !found {
		return adapters.ModeSimulated, nil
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
