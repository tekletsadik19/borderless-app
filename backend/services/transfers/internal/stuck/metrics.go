package stuck

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var (
	meter = otel.Meter("borderless/transfers")

	escalated, _ = meter.Int64Counter("borderless.transfers.stuck_escalations",
		metric.WithDescription("Transfers that became stuck in a step, by step"))
)

// CountEscalation counts a transfer that has just become stuck, by step (a
// step, never an ID, so labels stay low-cardinality).
func CountEscalation(s Stuck) {
	escalated.Add(context.Background(), 1, metric.WithAttributes(attribute.String("status", string(s.Status))))
}

// RegisterGauge reports how many transfers are stuck right now, by step, from
// the watchdog's latest scan. An alert on it (> 0 for long enough) is the page.
func RegisterGauge(w *Watchdog) {
	g, err := meter.Int64ObservableGauge("borderless.transfers.stuck",
		metric.WithDescription("Transfers currently over their step's time limit, by step"))
	if err != nil {
		return
	}
	_, _ = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		counts := map[string]int64{}
		for _, s := range w.Latest() {
			counts[string(s.Status)]++
		}
		for status, n := range counts {
			o.ObserveInt64(g, n, metric.WithAttributes(attribute.String("status", status)))
		}
		return nil
	}, g)
}
