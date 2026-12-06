package simulated

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/tfr"
)

type fakeStore struct {
	scenario string
	found    bool
}

func (f *fakeStore) GetMode(context.Context, string, string) (adapters.Mode, bool, error) {
	return "", false, nil
}

func (f *fakeStore) ActiveScenario(context.Context, string, string, string) (string, bool, error) {
	return f.scenario, f.found, nil
}

// fastLatency keeps these tests quick — the behavior under test is
// which outcome is chosen, not how long it takes to arrive at one.
var fastLatency = LatencyProfile{Min: time.Millisecond, Max: 2 * time.Millisecond}

func TestPayInAdapter_NoScenario_Succeeds(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{}, Latency: fastLatency, NoBaselineFailures: true}

	result, err := a.InitiatePayIn(context.Background(), adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t1"})
	if err != nil {
		t.Fatalf("InitiatePayIn() error = %v", err)
	}
	if result.Status != adapters.PayInStatusSettled {
		t.Fatalf("Status = %v, want Settled", result.Status)
	}
	if !result.Simulated {
		t.Fatal("Simulated = false, want true")
	}
	if result.PayInID == "" {
		t.Fatal("PayInID is empty")
	}
}

func TestPayInAdapter_ScenarioDown_Fails(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{scenario: ScenarioDown, found: true}, Latency: fastLatency}

	result, err := a.InitiatePayIn(context.Background(), adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t2"})
	if !errors.Is(err, ErrPartnerUnreachable) {
		t.Fatalf("InitiatePayIn() error = %v, want ErrPartnerUnreachable", err)
	}
	if result.Status != adapters.PayInStatusFailed {
		t.Fatalf("Status = %v, want Failed", result.Status)
	}
	if !result.Simulated {
		t.Fatal("Simulated = false, want true even on a failure result")
	}
}

func TestPayInAdapter_ScenarioDeclined_Fails(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{scenario: ScenarioDeclined, found: true}, Latency: fastLatency}

	_, err := a.InitiatePayIn(context.Background(), adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t3"})
	if !errors.Is(err, ErrDeclined) {
		t.Fatalf("InitiatePayIn() error = %v, want ErrDeclined", err)
	}
}

func TestPayInAdapter_UnrecognizedScenario_FailsSafe(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{scenario: "TYPO_SCENARIO", found: true}, Latency: fastLatency}

	_, err := a.InitiatePayIn(context.Background(), adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t4"})
	if !errors.Is(err, ErrPartnerUnreachable) {
		t.Fatalf("InitiatePayIn() error = %v, want ErrPartnerUnreachable (fail-safe default for an unrecognized scenario)", err)
	}
}

func TestPayInAdapter_ScenarioDelayed_TakesLongerThanBaseline(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{scenario: ScenarioDelayed, found: true}, Latency: fastLatency}

	start := time.Now()
	result, err := a.InitiatePayIn(context.Background(), adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t5"})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("InitiatePayIn() error = %v, want nil (delayed still succeeds)", err)
	}
	if result.Status != adapters.PayInStatusSettled {
		t.Fatalf("Status = %v, want Settled", result.Status)
	}
	if elapsed < fastLatency.Max*delayedLatencyMultiplier/2 {
		t.Fatalf("elapsed = %v, expected meaningfully longer than the non-delayed max (%v)", elapsed, fastLatency.Max)
	}
}

func TestPayInAdapter_ContextCancelled_ReturnsContextError(t *testing.T) {
	a := &PayInAdapter{Registry: &fakeStore{}, Latency: LatencyProfile{Min: time.Hour, Max: 2 * time.Hour}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := a.InitiatePayIn(ctx, adapters.PayInRequest{PartnerID: "sepa_demo_bank", TransferID: "t6"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("InitiatePayIn() error = %v, want context.Canceled", err)
	}
}

func TestPayoutAdapter_NoScenario_Succeeds(t *testing.T) {
	a := &PayoutAdapter{Registry: &fakeStore{}, Latency: fastLatency, NoBaselineFailures: true}

	result, err := a.InitiatePayout(context.Background(), payoutRequest("t7"))
	if err != nil {
		t.Fatalf("InitiatePayout() error = %v", err)
	}
	if result.Status != adapters.PayoutStatusPaid {
		t.Fatalf("Status = %v, want Paid", result.Status)
	}
	if !result.Simulated {
		t.Fatal("Simulated = false, want true")
	}
}

func TestPayoutAdapter_ScenarioDown_Fails(t *testing.T) {
	a := &PayoutAdapter{Registry: &fakeStore{scenario: ScenarioDown, found: true}, Latency: fastLatency}

	result, err := a.InitiatePayout(context.Background(), payoutRequest("t8"))
	if !errors.Is(err, ErrPartnerUnreachable) {
		t.Fatalf("InitiatePayout() error = %v, want ErrPartnerUnreachable", err)
	}
	if result.Status != adapters.PayoutStatusFailed {
		t.Fatalf("Status = %v, want Failed", result.Status)
	}
}

// TestPayoutAdapter_BaselineFailureRate_ProducesSomeFailures runs
// enough iterations with no forced scenario that the 2% baseline
// failure rate should surface at least one failure — proving the
// baseline path is reachable, not just the forced-scenario path.
func TestPayoutAdapter_BaselineFailureRate_ProducesSomeFailures(t *testing.T) {
	a := &PayoutAdapter{Registry: &fakeStore{}, Latency: fastLatency}

	failures := 0
	const iterations = 2000
	for i := 0; i < iterations; i++ {
		_, err := a.InitiatePayout(context.Background(), payoutRequest("t9"))
		if err != nil {
			failures++
		}
	}

	if failures == 0 {
		t.Fatalf("0 failures in %d iterations at a %.0f%% baseline failure rate — statistically implausible, check the RNG wiring", iterations, BaselineFailureRate*100)
	}
}

// payoutRequest is a payout with complete payer and payee information.
func payoutRequest(transferID string) adapters.PayoutRequest {
	return adapters.PayoutRequest{
		PartnerID: "telebirr", TransferID: transferID, RecipientRef: "+251900000000", Band: tfr.BandBelowThreshold,
		Travel: &tfr.Info{
			PayerName: "Abebe Bekele", PayerCustomerID: "u1", PayerAccount: "wallet:u1", PayerIdentityVerified: true,
			PayeeName: "Almaz Tadesse", PayeeAccount: "telebirr:+251900000000",
		},
	}
}

func TestPayoutAdapter_RefusesMissingInformation(t *testing.T) {
	a := NewPayoutAdapter(&fakeStore{})
	a.Latency = LatencyProfile{}
	a.NoBaselineFailures = true

	noTravel := payoutRequest("t20")
	noTravel.Travel = nil

	noBand := payoutRequest("t21")
	noBand.Band = 0

	highNoDOB := payoutRequest("t22") // at/above EUR 1,000 also needs DOB and country
	highNoDOB.Band = tfr.BandAtOrAboveThreshold

	for name, req := range map[string]adapters.PayoutRequest{"no information": noTravel, "no band": noBand, "dob missing": highNoDOB} {
		res, err := a.InitiatePayout(context.Background(), req)
		if !errors.Is(err, ErrMissingInformation) {
			t.Errorf("%s: err = %v, want ErrMissingInformation", name, err)
		}
		if res.Status != adapters.PayoutStatusFailed || res.FailureCode != adapters.FailureMissingInformation {
			t.Errorf("%s: result = %+v", name, res)
		}
	}

	highNoDOB.Travel.PayerDateOfBirth, highNoDOB.Travel.PayerCountry = "1990-04-05", "DE"
	if res, err := a.InitiatePayout(context.Background(), highNoDOB); err != nil || res.Status != adapters.PayoutStatusPaid {
		t.Fatalf("complete high-band payout: %+v, %v", res, err)
	}
}
