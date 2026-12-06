// Package observability gives every service the same logs, traces and
// metrics, so one money incident can be followed from the app's request
// through every service, Temporal activity and SQL query.
//
//   - Logs: structured JSON on stdout (Cloud Logging picks them up), tagged
//     with the service and — when the call carries a trace — trace_id and
//     span_id in the field names Cloud Logging links to Cloud Trace.
//     Attributes whose key names personal data are masked (see Redact).
//   - Traces and metrics: OpenTelemetry, exported over OTLP to the endpoint
//     in OTEL_EXPORTER_OTLP_ENDPOINT (in GKE: the Google-managed OTLP
//     endpoint or a collector). Without it, tracing stays in-process (IDs
//     still propagate, nothing is exported), so local dev needs nothing.
//   - Instrumentation helpers for gRPC servers and clients, HTTP handlers
//     (the Connect mobile fronts) and pgx pools.
//
// Personal data never goes into spans: gRPC and HTTP instrumentation record
// methods, status codes and timings, not payloads, and SQL spans record the
// statement text but not its arguments.
package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"net/http"
)

// NewLogger returns the process-wide structured logger for a service.
// Every service calls this once in main() and passes the result down via
// dependency injection rather than using the global slog default, so log
// lines are always tagged with which service emitted them. Use the
// *Context logging methods (InfoContext, ErrorContext) where a request
// context is at hand, so the line carries its trace.
func NewLogger(serviceName string) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: Redact,
	})
	return slog.New(traceHandler{handler}).With("service", serviceName)
}

// Setup installs the OpenTelemetry tracer and meter providers and the W3C
// trace-context propagator, and returns a shutdown function that flushes
// them (call it on exit). With OTEL_EXPORTER_OTLP_ENDPOINT unset nothing is
// exported. OTEL_TRACES_SAMPLER_ARG sets the share of new traces sampled
// (default 0.1); a trace started upstream keeps its upstream decision.
func Setup(ctx context.Context, serviceName string) (shutdown func(context.Context) error, err error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	// Schemaless, so it merges with the SDK's default resource whatever
	// semantic-conventions version that one carries.
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		attribute.String("service.name", serviceName),
		attribute.String("deployment.environment.name", envOr("DEPLOY_ENVIRONMENT", "local")),
	))
	if err != nil {
		return nil, fmt.Errorf("observability: resource: %w", err)
	}

	ratio := 0.1
	if v := os.Getenv("OTEL_TRACES_SAMPLER_ARG"); v != "" {
		if ratio, err = strconv.ParseFloat(v, 64); err != nil || ratio < 0 || ratio > 1 {
			return nil, fmt.Errorf("observability: OTEL_TRACES_SAMPLER_ARG must be 0-1, got %q", v)
		}
	}
	topts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))),
	}
	var mp *sdkmetric.MeterProvider
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" {
		texp, err := otlptracegrpc.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("observability: trace exporter: %w", err)
		}
		topts = append(topts, sdktrace.WithBatcher(texp))
		mexp, err := otlpmetricgrpc.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("observability: metric exporter: %w", err)
		}
		mp = sdkmetric.NewMeterProvider(sdkmetric.WithResource(res),
			sdkmetric.WithReader(sdkmetric.NewPeriodicReader(mexp, sdkmetric.WithInterval(60*time.Second))))
		otel.SetMeterProvider(mp)
	}
	tp := sdktrace.NewTracerProvider(topts...)
	otel.SetTracerProvider(tp)

	return func(ctx context.Context) error {
		err := tp.Shutdown(ctx)
		if mp != nil {
			err = errors.Join(err, mp.Shutdown(ctx))
		}
		return err
	}, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// GRPCServerOptions instruments a gRPC server and returns each call's trace
// ID to the caller in the "x-trace-id" response header, so a support case
// or an app error report can point at the exact trace.
func GRPCServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(traceIDHeader),
	}
}

func traceIDHeader(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		_ = grpc.SetHeader(ctx, metadata.Pairs("x-trace-id", sc.TraceID().String()))
	}
	return next(ctx, req)
}

// GRPCDialOptions instruments a gRPC client so the trace continues into the
// called service.
func GRPCDialOptions() []grpc.DialOption {
	return []grpc.DialOption{grpc.WithStatsHandler(otelgrpc.NewClientHandler())}
}

// HTTPHandler instruments an HTTP handler (a Connect mobile front): it
// continues the caller's trace and names spans after the route.
func HTTPHandler(h http.Handler, operation string) http.Handler {
	return otelhttp.NewHandler(h, operation)
}

// InstrumentPgx makes every query on pools built from cfg a child span of
// the calling request. Arguments are not recorded.
func InstrumentPgx(cfg *pgxpool.Config) {
	cfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithDisableQuerySpanNamePrefix())
}
