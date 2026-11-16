# backend/infra/k8s

Kustomize, no Helm. One base, one overlay per environment.

```
base/               the backend services (Deployment + Service each),
                    with local-dev defaults for their configuration
overlays/dev/       base + throwaway local infrastructure; what Tilt applies
overlays/staging/   base + staging overrides; what Argo CD syncs
check-staging.sh    refuses a staging render with anything mutable or local-only
```

Render either one with `kubectl kustomize backend/infra/k8s/overlays/<name>`.

## base/

- `namespace.yaml` — the `borderless` namespace everything lives in
- `ledger.yaml`, `transfers.yaml`, `partner-adapters.yaml`,
  `quotes-fx.yaml`, `compliance.yaml`, `identity-auth.yaml`,
  `savings.yaml`, `wallet.yaml` — the real services
- `service-template.yaml` — not deployed (not in `kustomization.yaml`);
  the manifest every new service's own manifest is copied from (see
  `backend/infra/tilt/README.md` "Adding a new service to the loop")

Nothing stateful or third-party belongs in `base/`.

## overlays/dev/

Local only, consumed by `backend/infra/tilt/Tiltfile`:

- `postgres.yaml` — one shared Postgres instance (init script
  provisions one database per service plus Temporal's two) on an
  `emptyDir` volume; production is per-service Postgres instances, see
  `docs/architecture/ARCHITECTURE.md` "Local dev environment strategy"
- `redpanda-host-fix.yaml` — privileged DaemonSet that raises a
  kind-node-wide kernel limit Redpanda needs (see
  `backend/infra/tilt/README.md` "Gotchas already hit and fixed here")
- `redpanda.yaml` — single-node Redpanda in `dev-container` mode
- `redis.yaml`
- `temporal.yaml` — Temporal server (`temporalio/auto-setup`, backed
  by the shared Postgres) + Temporal Web UI

Third-party images are pinned to a version and digest, never
`:latest`, so every machine runs the same bytes. Bump them on purpose.

## overlays/staging/

Synced by Argo CD from `main` (`backend/infra/argocd/staging.yaml`,
automated with self-heal and prune). The rules that keep it immutable:

- **Git is the only writer.** No `kubectl edit`/`apply` against
  staging — Argo reverts it. A rollback is a `git revert`.
- **Images are pinned by digest, written by CI.**
  `.github/workflows/backend-release.yml` builds each service on merge
  to `main`, pushes it, and commits the pushed `@sha256:` digest into
  this overlay's `images:` block. Never edit that block by hand.
- **Stateless only.** Postgres, Kafka, Redis and Temporal are
  provisioned outside Argo (Terraform / managed services, see
  `backend/infra/terraform/README.md`) so a sync can never prune data.
- **Pods never migrate or own their schema.** An Argo PreSync Job per
  service (`overlays/staging/migrations.yaml`) runs the service's image
  with `MIGRATE_ONLY=true` as the database owner, applies the schema,
  and creates and grants the service's runtime login (see
  `backend/libs/pgaccess`). The Deployment then runs as that login with
  `RUN_MIGRATIONS=false`: SELECT and INSERT everywhere, UPDATE only on
  the tables listed in the service's `MutableTables`. Because a
  migration runs while the previous version is still serving, write it
  to work with both versions.
- **No secrets in git.** The overlay replaces every dev literal with a
  `secretKeyRef`; the Secrets it names (listed at the top of its
  `kustomization.yaml`) must be synced into the namespace from Secret
  Manager.

`check-staging.sh` enforces the first three mechanically and runs in
CI on every backend pull request.

**Status:** the layout, checks, and release workflow exist; no staging
cluster, registry, or Secrets exist yet, so nothing has been deployed
through this path. The release workflow does nothing until its
repository variables are set (see the comment at the top of that file).

See `docs/architecture/ARCHITECTURE.md` §8 (Technology) for the target
stack (GKE, Linkerd mTLS).
