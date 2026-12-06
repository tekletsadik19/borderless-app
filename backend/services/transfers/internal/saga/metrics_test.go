package saga

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func collect(t *testing.T, r *sdkmetric.ManualReader) map[string]metricdata.Aggregation {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]metricdata.Aggregation{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = m.Data
		}
	}
	return out
}

func TestRailOf(t *testing.T) {
	for in, want := range map[string]string{"telebirr:911": "telebirr", "mpesa:+254": "mpesa", "nocolon": "unknown", ":x": "unknown", "": "unknown"} {
		if got := railOf(in); got != want {
			t.Errorf("railOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// The payout latency SLI is recorded by rail and outcome, and a transfer's
// final state is counted, with no identifiers in the labels.
func TestPayoutAndFinishedMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))

	ok := &Activities{Compliance: &fakeCompliance{}, Partners: &fakePartners{payout: PartnerResult{ID: "p", Succeeded: true}}}
	if _, err := ok.InitiatePayout(context.Background(), testInput, testQuote()); err != nil {
		t.Fatal(err)
	}
	bad := &Activities{Compliance: &fakeCompliance{}, Partners: &fakePartners{err: errors.New("down")}}
	_, _ = bad.InitiatePayout(context.Background(), testInput, testQuote())
	countFinished(context.Background(), "telebirr", outcomeCompleted)

	got := collect(t, reader)
	h, isHist := got["borderless.payout.duration"].(metricdata.Histogram[float64])
	if !isHist || len(h.DataPoints) != 2 {
		t.Fatalf("payout duration = %#v", got["borderless.payout.duration"])
	}
	seen := map[string]bool{}
	for _, dp := range h.DataPoints {
		rail, _ := dp.Attributes.Value("rail")
		outcome, _ := dp.Attributes.Value("outcome")
		seen[rail.AsString()+"/"+outcome.AsString()] = true
		if dp.Attributes.Len() != 2 {
			t.Fatalf("unexpected labels: %v", dp.Attributes)
		}
	}
	if !seen["telebirr/ok"] || !seen["telebirr/error"] {
		t.Fatalf("seen = %v", seen)
	}
	if c, isSum := got["borderless.transfers.finished"].(metricdata.Sum[int64]); !isSum || len(c.DataPoints) != 1 || c.DataPoints[0].Value != 1 {
		t.Fatalf("finished = %#v", got["borderless.transfers.finished"])
	}
}
