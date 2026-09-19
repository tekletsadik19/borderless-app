# service-template

Starting point for every new Borderless backend service. Do not deploy
this service itself — copy the directory, rename the module, and build
from here.

## Using this template for a new service

```
cp -r backend/services/service-template backend/services/<new-service>
cd backend/services/<new-service>
# edit go.mod: module github.com/borderless/backend/services/<new-service>
# edit main.go: observability.NewLogger("<new-service>")
go mod tidy
cd ../../.. && go work use ./backend/services/<new-service>
```

Then add the new module path to `backend/go.work` (the `go work use`
command above does this automatically) and to
`.github/workflows/backend-ci.yml`'s path filters if it should trigger
its own CI job.

## What every service must keep from this template

- **Structured logging** via `backend/libs/observability` — tagged with
  the service name, never `fmt.Println` or the bare `log` package.
- **Config** via `backend/libs/config` — required env vars fail fast at
  startup, not deep inside a request handler.
- **`/healthz`** endpoint — Kubernetes liveness/readiness probes depend
  on it.
- **Graceful shutdown** on `SIGTERM` — required for zero-downtime
  rolling deploys; do not remove the signal-handling block in `main.go`.
- **Idempotency keys** (`backend/libs/idempotency`) on every
  money-mutating operation.
- **Transactional outbox** (`backend/libs/outbox`) for every event this
  service publishes — never publish to Kafka directly from a request
  handler.
- If this service calls an external partner, it must do so only through
  `backend/services/partner-adapters`, never directly — see
  `docs/architecture/ARCHITECTURE.md` "Adapter/simulator pattern".

## Running locally

```
go run .
curl localhost:8080/healthz
```

Or via the platform-wide dev loop once `backend/infra/tilt/Tiltfile` is
implemented: `tilt up` from the repo root.

## Building the container

```
docker build -f Dockerfile --build-arg SERVICE=service-template -t borderless/service-template ../../..
```

(Build context is the repo root — see the comment at the top of
`Dockerfile`.)
