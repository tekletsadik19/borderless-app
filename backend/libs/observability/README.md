# libs/observability

Logs, traces and metrics for every service (#52). In `main()`:

```go
logger := observability.NewLogger("wallet")
shutdown, err := observability.Setup(ctx, "wallet") // defer shutdown(flushCtx)
grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
conn, err := grpc.NewClient(addr, append(observability.GRPCDialOptions(), creds)...)
httpServer.Handler = observability.HTTPHandler(mux, "wallet-http")
observability.InstrumentPgx(poolConfig) // in the service's postgres.NewPool
```

transfers also puts the Temporal OpenTelemetry interceptor on its client, so
workflows and activities join the trace of the request that started them.

| Env var | Default | Effect |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | unset | OTLP/gRPC endpoint for traces and metrics (in GKE, the OpenTelemetry collector that forwards to Cloud Trace and Cloud Monitoring — set up with #54). Unset: nothing is exported, but trace IDs still propagate and appear in logs. |
| `OTEL_TRACES_SAMPLER_ARG` | `0.1` | Share of new traces sampled; an incoming trace keeps its caller's decision. |
| `DEPLOY_ENVIRONMENT` | `local` | `deployment.environment.name` on every span and metric. |
| `GOOGLE_CLOUD_PROJECT` | unset | Adds `logging.googleapis.com/trace` to log lines so Cloud Logging links them to Cloud Trace. |

**Personal data:** log attributes whose key names personal data or a
credential (name, phone, iban, email, address, token, otp, …) are masked to
`[redacted]`; spans carry methods, status codes and timings, never request
bodies or SQL arguments. Every gRPC response carries its trace ID in the
`x-trace-id` header so a support case can point at the exact trace.

Every service that exists is wired (identity-auth, compliance, partner-adapters
and recipients joined in #52 part 2). The back office adopts it when it lands (#64).
No deployment sets `OTEL_EXPORTER_OTLP_ENDPOINT` yet: until the collector exists
(#54) spans stay in-process and the trace ID still reaches logs and responses.
