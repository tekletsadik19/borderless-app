package registry

import (
	"context"
	"errors"
	"testing"

	"github.com/borderless/backend/libs/adapters"
)

type fakeStore struct {
	modes     map[string]adapters.Mode
	scenarios map[string]string
}

func newFakeStore() *fakeStore {
	return &fakeStore{modes: map[string]adapters.Mode{}, scenarios: map[string]string{}}
}

func (f *fakeStore) GetMode(_ context.Context, capability, partnerID string) (adapters.Mode, bool, error) {
	mode, found := f.modes[capability+"/"+partnerID]
	return mode, found, nil
}

func (f *fakeStore) ActiveScenario(_ context.Context, capability, partnerID, targetRef string) (string, bool, error) {
	if s, found := f.scenarios[capability+"/"+partnerID+"/"+targetRef]; found {
		return s, true, nil
	}
	if s, found := f.scenarios[capability+"/"+partnerID+"/*"]; found {
		return s, true, nil
	}
	return "", false, nil
}

func TestRegistry_Mode_DefaultsToSimulated(t *testing.T) {
	r := New(newFakeStore())

	mode, err := r.Mode(context.Background(), CapabilityPayout, "telebirr")
	if err != nil {
		t.Fatalf("Mode() error = %v", err)
	}
	if mode != adapters.ModeSimulated {
		t.Fatalf("Mode() = %v, want ModeSimulated when no row configured", mode)
	}
}

func TestRegistry_Mode_UsesConfiguredValue(t *testing.T) {
	store := newFakeStore()
	store.modes[CapabilityPayout+"/telebirr"] = adapters.ModeLiveSandbox
	r := New(store)

	mode, err := r.Mode(context.Background(), CapabilityPayout, "telebirr")
	if err != nil {
		t.Fatalf("Mode() error = %v", err)
	}
	if mode != adapters.ModeLiveSandbox {
		t.Fatalf("Mode() = %v, want ModeLiveSandbox", mode)
	}
}

func TestRegistry_Mode_IsPerPartner(t *testing.T) {
	store := newFakeStore()
	store.modes[CapabilityPayout+"/telebirr"] = adapters.ModeLiveSandbox
	r := New(store)

	mode, err := r.Mode(context.Background(), CapabilityPayout, "mpesa")
	if err != nil {
		t.Fatalf("Mode() error = %v", err)
	}
	if mode != adapters.ModeSimulated {
		t.Fatalf("Mode() for a different partner = %v, want ModeSimulated (unaffected by telebirr's config)", mode)
	}
}

func TestRegistry_Scenario_WildcardMatchesAnyTarget(t *testing.T) {
	store := newFakeStore()
	store.scenarios[CapabilityPayout+"/telebirr/*"] = "DOWN"
	r := New(store)

	scenario, found, err := r.Scenario(context.Background(), CapabilityPayout, "telebirr", "+43000000000")
	if err != nil {
		t.Fatalf("Scenario() error = %v", err)
	}
	if !found || scenario != "DOWN" {
		t.Fatalf("Scenario() = (%q, %v), want (DOWN, true)", scenario, found)
	}
}

func TestRegistry_Scenario_SpecificTargetTakesPrecedenceOverWildcard(t *testing.T) {
	store := newFakeStore()
	store.scenarios[CapabilityPayout+"/telebirr/*"] = "DOWN"
	store.scenarios[CapabilityPayout+"/telebirr/+43111111111"] = "DECLINED"
	r := New(store)

	scenario, found, err := r.Scenario(context.Background(), CapabilityPayout, "telebirr", "+43111111111")
	if err != nil {
		t.Fatalf("Scenario() error = %v", err)
	}
	if !found || scenario != "DECLINED" {
		t.Fatalf("Scenario() = (%q, %v), want (DECLINED, true) — specific target should win over wildcard", scenario, found)
	}
}

func TestRegistry_Scenario_NoneActive(t *testing.T) {
	r := New(newFakeStore())

	_, found, err := r.Scenario(context.Background(), CapabilityPayout, "telebirr", "+43000000000")
	if err != nil {
		t.Fatalf("Scenario() error = %v", err)
	}
	if found {
		t.Fatal("Scenario() found = true, want false when no override is configured")
	}
}

func TestRegistry_SimulationAllowedByDefault(t *testing.T) {
	store := newFakeStore()
	store.modes[CapabilityKYC+"/sumsub"] = adapters.ModeSimulated
	for _, r := range []*Registry{New(store), NewWithPolicy(store, true)} {
		if !r.SimulationAllowed() {
			t.Fatal("simulation should be allowed")
		}
		for _, partner := range []string{"sumsub", "unconfigured"} {
			if mode, err := r.Mode(context.Background(), CapabilityKYC, partner); err != nil || mode != adapters.ModeSimulated {
				t.Fatalf("%s: Mode() = %v, %v; want SIMULATED", partner, mode, err)
			}
		}
	}
}

func TestRegistry_SimulationDisallowed_FailsClosed(t *testing.T) {
	store := newFakeStore()
	store.modes[CapabilityPayout+"/telebirr"] = adapters.ModeSimulated // explicit row
	r := NewWithPolicy(store, false)
	if r.SimulationAllowed() {
		t.Fatal("SimulationAllowed() = true")
	}
	for _, partner := range []string{"telebirr", "unconfigured"} { // explicit row, then the default
		mode, err := r.Mode(context.Background(), CapabilityPayout, partner)
		if !errors.Is(err, ErrSimulationNotAllowed) || mode != "" {
			t.Fatalf("%s: Mode() = %q, %v; want ErrSimulationNotAllowed", partner, mode, err)
		}
	}
}

func TestRegistry_SimulationDisallowed_LiveModesUnaffected(t *testing.T) {
	store := newFakeStore()
	store.modes[CapabilityKYC+"/sumsub"] = adapters.ModeLiveProd
	store.modes[CapabilityPayout+"/mpesa"] = adapters.ModeLiveSandbox
	r := NewWithPolicy(store, false)
	if mode, err := r.Mode(context.Background(), CapabilityKYC, "sumsub"); err != nil || mode != adapters.ModeLiveProd {
		t.Fatalf("LIVE_PROD: %v, %v", mode, err)
	}
	if mode, err := r.Mode(context.Background(), CapabilityPayout, "mpesa"); err != nil || mode != adapters.ModeLiveSandbox {
		t.Fatalf("LIVE_SANDBOX: %v, %v", mode, err)
	}
}
