package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"
)

func logTo(buf *bytes.Buffer) *slog.Logger {
	return slog.New(traceHandler{slog.NewJSONHandler(buf, &slog.HandlerOptions{ReplaceAttr: Redact})})
}

func line(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &m); err != nil {
		t.Fatalf("log line %q: %v", buf.String(), err)
	}
	return m
}

func TestRedact_MasksPersonalDataAndCredentials(t *testing.T) {
	var buf bytes.Buffer
	logTo(&buf).Info("x",
		"recipient_name", "Tigist Alemu", "phone", "+251911223344", "payee_iban", "DE89...",
		"authorization", "Bearer abc", "otp_code", "123456",
		"transfer_id", "t-1", "amount_minor", 5000, "service", "wallet", "check", "stale_hold", "partner_reference", "p-1")
	m := line(t, &buf)
	for _, k := range []string{"recipient_name", "phone", "payee_iban", "authorization", "otp_code"} {
		if m[k] != "[redacted]" {
			t.Errorf("%s = %v, want redacted", k, m[k])
		}
	}
	for k, want := range map[string]any{"transfer_id": "t-1", "amount_minor": 5000.0, "service": "wallet", "check": "stale_hold", "partner_reference": "p-1"} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v (not personal data)", k, m[k], want)
		}
	}
}

func TestLogger_AddsTheTraceOfTheContext(t *testing.T) {
	shutdown, err := Setup(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	ctx, span := otel.Tracer("test").Start(context.Background(), "op")
	defer span.End()

	var buf bytes.Buffer
	logTo(&buf).InfoContext(ctx, "with trace")
	m := line(t, &buf)
	if m["trace_id"] != span.SpanContext().TraceID().String() || m["span_id"] != span.SpanContext().SpanID().String() {
		t.Fatalf("trace fields = %v", m)
	}

	buf.Reset()
	logTo(&buf).Info("without trace")
	if _, ok := line(t, &buf)["trace_id"]; ok {
		t.Fatal("trace_id added without a span in context")
	}
}

func TestSetup_RejectsABadSampler(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "2")
	if _, err := Setup(context.Background(), "test"); err == nil || !strings.Contains(err.Error(), "SAMPLER") {
		t.Fatalf("err = %v", err)
	}
}

func TestGRPC_TraceContinuesAndTheTraceIDComesBack(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "1")
	shutdown, err := Setup(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer(GRPCServerOptions()...)
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	conn, err := grpc.NewClient("passthrough:///buf",
		append(GRPCDialOptions(),
			grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
			grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	ctx, span := otel.Tracer("test").Start(context.Background(), "caller")
	defer span.End()
	var hdr metadata.MD
	if _, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{}, grpc.Header(&hdr)); err != nil {
		t.Fatal(err)
	}
	got := hdr.Get("x-trace-id")
	if len(got) != 1 || got[0] != span.SpanContext().TraceID().String() {
		t.Fatalf("x-trace-id = %v, want the caller's trace %s", got, span.SpanContext().TraceID())
	}
}
