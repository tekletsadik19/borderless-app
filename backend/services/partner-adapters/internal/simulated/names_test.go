package simulated

import (
	"context"
	"errors"
	"testing"

	"github.com/borderless/backend/libs/adapters"
)

func TestSimulatedHolder_MatchesTheIOSStub(t *testing.T) {
	// Same results as StubRecipientsClient.resolvedName(for:): the digit
	// sum picks the holder.
	for ref, want := range map[string]string{"911223344": "Selam Tesfaye", "911223345": "Tigist Alemu"} {
		if got, ok := SimulatedHolder(ref); !ok || got != want {
			t.Errorf("SimulatedHolder(%s) = %q, %v; want %q", ref, got, ok, want)
		}
	}
	for _, ref := range []string{"911223300", "12345678", ""} {
		if _, ok := SimulatedHolder(ref); ok {
			t.Errorf("SimulatedHolder(%q) found, want unknown", ref)
		}
	}
}

func TestNameResolver_ForcedDownFails(t *testing.T) {
	store := &fakeStore{scenario: ScenarioDown, found: true}
	r := &NameResolver{Registry: store, Latency: fastLatency}
	_, err := r.ResolveAccountName(context.Background(), adapters.AccountNameRequest{PartnerID: "telebirr", AccountRef: "911223344"})
	if !errors.Is(err, ErrPartnerUnreachable) {
		t.Fatalf("err = %v, want ErrPartnerUnreachable", err)
	}
}

func TestNameResolver_FoundAndUnknown(t *testing.T) {
	r := &NameResolver{Registry: &fakeStore{}, Latency: fastLatency, NoBaselineFailures: true}
	got, err := r.ResolveAccountName(context.Background(), adapters.AccountNameRequest{PartnerID: "telebirr", AccountRef: "911223344"})
	if err != nil || !got.Found || got.Name != "Selam Tesfaye" || !got.Simulated {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = r.ResolveAccountName(context.Background(), adapters.AccountNameRequest{PartnerID: "telebirr", AccountRef: "911223300"})
	if err != nil || got.Found {
		t.Fatalf("unknown account: got %+v, %v", got, err)
	}
}
