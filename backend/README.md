# backend

All 20 Borderless backend services, one Go workspace (`go.work`),
one language, one CI pipeline — see
`docs/architecture/ARCHITECTURE.md` "Backend language decision" for why
this is all-Go rather than the briefing's original Kotlin+Go split.

## Layout

```
services/<name>/     one Go module per service (own go.mod)
libs/                shared Go modules used by every service:
  outbox/             transactional outbox — required for any Kafka publish
  idempotency/         UUIDv7 idempotency keys — required for money-mutating ops
  adapters/            partner-integration port interfaces (Payout/PayIn/KYC/Biller)
  observability/       structured logging convention
  config/               env-var loading convention
infra/
  terraform/            GCP infra as code
  k8s/                   base manifests / Helm charts
  tilt/                   Tiltfile + kind cluster config for local dev
```

Only `libs` and `services/service-template` exist as real Go modules
today. Every other `services/*` directory is a placeholder with a
README describing its intended purpose — see
`docs/architecture/ARCHITECTURE.md` "Phased Build Sequence" for build
order, and use `make new-service NAME=<name>` (from the repo root) to
turn a placeholder into a real module from the template.

## Common commands

Run from the repo root:

```
make backend-build       # go build every module
make backend-test        # go test every module
make backend-vet         # go vet every module
make backend-lint        # golangci-lint (install: brew install golangci-lint)
make backend-vulncheck   # govulncheck (install: go install golang.org/x/vuln/cmd/govulncheck@latest)
make backend-tidy        # go mod tidy every module
make new-service NAME=x  # scaffold backend/services/x from service-template
```

## Adding a service to the workspace

`go work use ./services/<name>` (or `make new-service NAME=<name>`,
which does this for you) — every module must be registered in
`go.work` or it won't build/test as part of the workspace.
