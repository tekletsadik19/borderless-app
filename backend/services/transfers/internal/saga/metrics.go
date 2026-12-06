package saga

import (
	"context"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The money-path SLIs (docs/slo/slos.md) that only the saga can measure.
// Instruments come from the global meter provider set up by
// observability.Setup; without one they are no-ops, so tests and local runs
// need nothing. Attributes are the payout rail and the outcome, never an ID
// or a person: metric labels must stay low-cardinality and free of personal data.
var (
	meter = otel.Meter("borderless/transfers")

	payoutDuration, _ = meter.Float64Histogram("borderless.payout.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time the payout partner took to answer a payout, by rail and outcome"),
		metric.WithExplicitBucketBoundaries(0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120))

	transfersFinished, _ = meter.Int64Counter("borderless.transfers.finished",
		metric.WithDescription("Transfers that reached a final state, by rail and outcome"))
)

// Outcomes.
const (
	outcomeCompleted = "completed"
	outcomeFailed    = "failed"
	outcomeOK        = "ok"
	outcomeRefused   = "refused"
	outcomeError     = "error"
)

// railOf is the payout partner of "<partner>:<account>": the rail an SLI is
// reported for. Anything unparseable is "unknown".
func railOf(recipientID string) string {
	if p, _, ok := strings.Cut(recipientID, ":"); ok && p != "" {
		return p
	}
	return "unknown"
}

func observePayout(ctx context.Context, rail, outcome string, took time.Duration) {
	payoutDuration.Record(ctx, took.Seconds(), metric.WithAttributes(attribute.String("rail", rail), attribute.String("outcome", outcome)))
}

func countFinished(ctx context.Context, rail, outcome string) {
	transfersFinished.Add(ctx, 1, metric.WithAttributes(attribute.String("rail", rail), attribute.String("outcome", outcome)))
}
