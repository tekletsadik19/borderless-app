package observability

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler adds the current span's IDs to every record logged with a
// context, under the keys Cloud Logging uses to link a log line to its
// trace ("logging.googleapis.com/trace" needs the project, so the plain IDs
// are written and GOOGLE_CLOUD_PROJECT, when set, adds the full name).
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
			slog.Bool("trace_sampled", sc.IsSampled()),
		)
		if p := os.Getenv("GOOGLE_CLOUD_PROJECT"); p != "" {
			r.AddAttrs(slog.String("logging.googleapis.com/trace", "projects/"+p+"/traces/"+sc.TraceID().String()))
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(as)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}

// piiKeys are attribute-key fragments that name personal data. Any log
// attribute whose key contains one is masked, wherever it is logged from:
// logs are copied to more places and kept longer than databases are
// audited, so personal data must not reach them even by mistake.
var piiKeys = []string{
	"name", "phone", "msisdn", "email", "iban", "address", "dob", "birth",
	"passport", "national_id", "document", "account_number", "account_ref",
	"card", "pan", "otp", "pin", "password", "secret", "token", "authorization",
}

// notPII are keys that contain a fragment above but are known to be safe.
var notPII = map[string]bool{
	"service": true, "check": true, "span_id": true, "trace_id": true,
	"partner_reference": true, "token_type": true, "file_name": true,
	"operation_name": true, "event_name": true, "queue_name": true,
}

// Redact is a slog ReplaceAttr that masks attributes whose key names
// personal data or a credential.
func Redact(_ []string, a slog.Attr) slog.Attr {
	k := strings.ToLower(a.Key)
	if notPII[k] || a.Value.Kind() == slog.KindGroup {
		return a
	}
	for _, frag := range piiKeys {
		if strings.Contains(k, frag) {
			return slog.String(a.Key, "[redacted]")
		}
	}
	return a
}
