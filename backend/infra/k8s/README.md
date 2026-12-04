# backend/infra/k8s

Kustomize, no Helm. One base, one overlay per environment.

```
base/               the backend services (Deployment + Service each),
                    with local-dev defaults for their configuration
overlays/dev/       base + throwaway local infrastructure; what Tilt applies
overlays/staging/   base + staging overrides; what Argo CD syncs
overlays/prod/      base + production overrides, identities and secrets sync
check-staging.sh    refuses a staging render with anything mutable or local-only
check-prod.sh       the same for prod, stricter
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

## overlays/prod/

Staging's rules, plus what production needs
(`backend/infra/argocd/prod.yaml` syncs it; infrastructure in
`backend/infra/terraform/envs/prod`):

- **Secrets from Secret Manager through the External Secrets Operator**
  (`external-secrets.yaml`). Each workload has its own Kubernetes service
  account, bound by Workload Identity to its own Google service account;
  each ExternalSecret reads through a SecretStore that authenticates as
  that workload, so ESO can fetch only what the workload itself may
  read, and holds no Google permissions of its own. Migration Jobs run
  as a separate `<service>-migrate` identity, the only one that can read
  the owner DSN.

  *Why ESO rather than the GKE Secret Manager add-on (CSI driver):* the
  services and the staging overlay read secrets as environment variables
  from Kubernetes Secrets (`secretKeyRef`); ESO produces exactly those,
  so no service or manifest changes shape. The CSI driver mounts files
  into pods and only syncs to Kubernetes Secrets as a side feature tied
  to a pod mount, which the migration Jobs would also need. ESO's
  per-workload SecretStores also give per-service least privilege
  without granting one controller identity access to everything. The
  cost is one more controller to run and patch, and secrets at rest in
  etcd (encrypted with our KMS key, `modules/gke`).
- **Migration Jobs are Sync-phase hooks in wave -1**, not PreSync: the
  Secrets they read are created by ExternalSecrets in the same sync
  (waves -3/-2), which PreSync would run before. Wave -1 still completes
  before any Deployment (wave 0) rolls.
- **Hardened pods:** the namespace enforces the `restricted` Pod Security
  profile; every pod runs non-root with a read-only root filesystem, no
  capabilities, RuntimeDefault seccomp, and no Kubernetes API token.
  NetworkPolicy admits ingress only from inside the namespace;
  a LimitRange gives every container default requests and a memory limit.
- **No development switch:** `AUTH_ENV`, `ALLOW_DEMO_USER`,
  `WALLET_FUNDS_CHECK`, `OPS_ADMIN_TOKEN` are removed. identity-auth
  therefore refuses to start until real OTP and attestation vendors
  exist — production fails closed.
- **Per-installation values** (project id, cluster, Temporal Cloud
  endpoint) live only in `environment.yaml`, copied in by kustomize
  `replacements`.
- **Images by digest, promoted, never built for prod.** The release
  workflow only ever writes staging's digests. Promotion (#84, not built)
  will be a pull request that copies digests staging has run into this
  overlay's `images:` block, rewritten to the prod registry, and fills
  `environment.yaml`.

`check-prod.sh` enforces all of it. Pull-request CI runs it with
`PROD_UNPROMOTED_OK=1`, which tolerates only the two things promotion
will provide (bare base images, `REPLACE_ME` placeholders); promotion
and anyone about to sync prod run it without.

See `docs/architecture/ARCHITECTURE.md` §8 (Technology) for the target
stack (GKE, Linkerd mTLS).
