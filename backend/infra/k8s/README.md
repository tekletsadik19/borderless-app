# backend/infra/k8s

## base/

Raw manifests (no Helm yet) for local dev, consumed by
`backend/infra/tilt/Tiltfile`:

- `namespace.yaml` — the `borderless` namespace everything else lives in
- `postgres.yaml` — one shared Postgres instance for local dev (init
  script provisions the `ledger`, `temporal`, `temporal_visibility`,
  `partner_adapters`, `quotes_fx`, and `compliance` databases);
  production is per-service Postgres instances, see
  `docs/architecture/ARCHITECTURE.md` "Local dev environment strategy"
- `redpanda-host-fix.yaml` — privileged DaemonSet that raises a
  kind-node-wide kernel limit Redpanda needs (see
  `backend/infra/tilt/README.md` "Gotchas already hit and fixed here")
- `redpanda.yaml` — single-node Redpanda in `dev-container` mode
- `redis.yaml`
- `temporal.yaml` — Temporal server (`temporalio/auto-setup`, backed
  by the shared Postgres) + Temporal Web UI
- `service-template.yaml` — not deployed itself; the manifest every
  new service's own manifest is copied from (see
  `backend/infra/tilt/README.md` "Adding a new service to the loop")
- `ledger.yaml`, `transfers.yaml`, `partner-adapters.yaml`,
  `quotes-fx.yaml`, `compliance.yaml` — the real services

## Staging/prod

Not yet implemented — will be Helm charts (or Kustomize overlays of
`base/`) plus Linkerd mTLS policy, applied via CI/CD to GKE. Do not
reuse `base/postgres.yaml` as a starting point for that: it's a single
instance with an `emptyDir` volume, a deliberate local-dev-only
simplification.

See `docs/architecture/ARCHITECTURE.md` §8 (Technology) for the target
stack.
