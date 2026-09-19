// Package observability wires up the shared logging convention every
// service uses, so logs are structured and consistent across all 20
// services from the start. Tracing (OpenTelemetry) and metrics
// (Prometheus) exporters are added here once the platform's collector
// endpoint exists (see docs/architecture/ARCHITECTURE.md "Local dev").
package observability

import (
	"log/slog"
	"os"
)

// NewLogger returns the process-wide structured logger for a service.
// Every service calls this once in main() and passes the result down
// via dependency injection rather than using the global slog default,
// so log lines are always tagged with which service emitted them.
func NewLogger(serviceName string) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	return slog.New(handler).With("service", serviceName)
}
