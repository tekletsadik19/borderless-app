# backend/infra/tilt

`tilt up` from here brings up the entire simulated platform on a
laptop: Postgres, Redpanda, Temporal (+ Web UI), Redis, and every real
backend service (currently `ledger`, `transfers`, `partner-adapters`,
`quotes-fx`, `compliance`, `identity-auth`, `savings`, `wallet`), matching the real
GKE target environment closely enough that "works locally, breaks in
the cluster" surprises don't happen. See
`docs/architecture/ARCHITECTURE.md` "Local dev environment strategy"
for why this is Tilt+kind rather than docker-compose, and [GitHub
issue #3](https://github.com/tekletsadik19/borderless-app/issues/3).

## Prerequisites

```
brew install kind tilt-dev/tap/tilt
```

Docker must be running (`docker info` should succeed).

## Running it

```
kind create cluster --config backend/infra/tilt/kind-config.yaml --name borderless
tilt up -f backend/infra/tilt/Tiltfile
```

Tilt opens its web UI (default `http://localhost:10350`) showing build
and readiness status for every resource. Once everything is green:

- Ledger: `grpcurl -plaintext localhost:8081 list`
- Transfers: `grpcurl -plaintext localhost:8082 list` (see
  `backend/services/transfers/README.md` for example calls)
- Partner adapters: `grpcurl -plaintext localhost:8083 list` (see
  `backend/services/partner-adapters/README.md` for example calls)
- Quotes/FX: `grpcurl -plaintext localhost:8084 list` (see
  `backend/services/quotes-fx/README.md` for example calls)
- Compliance: `grpcurl -plaintext localhost:8085 list` (see
  `backend/services/compliance/README.md` for example calls)
- Savings: `grpcurl -plaintext -H x-user-id:alice localhost:8087 list`
- Wallet: `grpcurl -plaintext -H x-user-id:alice localhost:8088 list`
  (gRPC); `localhost:8089` is its bearer-authenticated mobile HTTP front
- Temporal Web UI: `http://localhost:8233`

`Ctrl-C` stops Tilt; the kind cluster keeps running until you delete
it (`kind delete cluster --name borderless`).

For a one-shot, non-interactive run (used for scripted smoke tests,
not daily dev use):

```
tilt ci -f backend/infra/tilt/Tiltfile
```

**First run on a brand-new cluster is slow** (5-10 minutes) because
kind's containerd has its own image store, separate from your host
Docker daemon's — `postgres`, `redpanda`, `temporal`, and `temporal-ui`
all get pulled fresh from Docker Hub the first time, regardless of
whether you already have them cached locally. `tilt ci`'s default
timeout can be too short for this; pass `--timeout 10m` (or just run
`tilt up` interactively and watch it finish) the first time on a new
cluster. Subsequent runs against the same cluster are fast.

## Adding a new service to the loop

1. `make new-service NAME=<name>` from the repo root (see root
   `Makefile` and `backend/services/service-template/README.md`).
2. Copy `backend/infra/k8s/base/service-template.yaml` to
   `<name>.yaml` in the same directory, rename every
   `service-template` occurrence, and add whatever env vars the
   service needs (see `ledger.yaml`'s `DATABASE_URL` or
   `transfers.yaml`'s `TEMPORAL_HOST_PORT` for real examples).
3. Add the new YAML file to `backend/infra/k8s/base/kustomization.yaml`'s
   `resources` list (Tilt applies the `overlays/dev` render, which
   includes the base).
4. In this `Tiltfile`, add a `docker_build(...)` block pointing at the
   service's `Dockerfile` and a `k8s_resource(...)` block with a free
   local port for `port_forwards`.
5. For staging: add the service to `SERVICES` in
   `.github/workflows/backend-release.yml`, and to
   `backend/infra/k8s/overlays/staging/kustomization.yaml` if any of
   its env vars are dev-only literals.

## Gotchas already hit and fixed here (don't rediscover these)

- **Redpanda crash-loops with "Could not setup Async I/O"**: Seastar
  (Redpanda's runtime) needs more kernel AIO contexts than Docker
  Desktop's Linux VM allows by default
  (`/proc/sys/fs/aio-max-nr`), and that's a single value shared by the
  *whole VM kernel* — not something a pod spec can set, since it isn't
  namespaced per-container. Fixed by `redpanda-host-fix.yaml`, a
  privileged DaemonSet that raises it on every kind node automatically
  — no manual host step needed. If you ever see this error again after
  changing the kind config (e.g. adding worker nodes), the DaemonSet
  already covers new nodes too (it's a DaemonSet, not a one-off Job).
- **`temporal-ui` crash-loops with `config file corrupted: ... cannot
  unmarshal !!str "tcp://..." into int`**: Kubernetes auto-injects
  `<SERVICE_NAME>_PORT`-style env vars into every pod for every
  Service in the namespace — including a service's *own* name, if that
  Service already existed when the pod started. `temporal-ui`'s own
  config loader reads an env var that collides with one of these.
  Fixed by setting `enableServiceLinks: false` on every pod spec in
  `base/` (not just `temporal-ui`'s) — this is generally the right
  default for any service in this cluster, not a one-off patch.
- **A locally-built image shows `ImagePullBackOff`/`ErrImagePull`
  after `kind load docker-image`**: Kubernetes defaults to
  `imagePullPolicy: Always` for `:latest`-tagged images, so it tries
  to pull from a registry instead of using the image kind just loaded.
  Tilt's own `docker_build` handles this for you automatically (it's
  why `ledger`/`transfers` never hit this) — but every manifest in
  `base/` also sets `imagePullPolicy: IfNotPresent` explicitly, so a
  manifest still works correctly if you ever `kubectl apply` it
  outside of Tilt (e.g. while testing a new service before wiring it
  into the Tiltfile — see "Adding a new service" above).

## What's deliberately out of scope here

- **Linkerd mTLS**: the target production environment enables it (see
  `docs/architecture/ARCHITECTURE.md` §Technology), but it isn't
  needed for this Tiltfile's actual job — a fast local inner loop —
  and adds real setup complexity (control-plane install, CRDs,
  sidecar injection). Tracked as a follow-up once it's actually
  blocking something, not added speculatively here.
- **Persistent storage**: Postgres uses an `emptyDir` volume — data is
  lost on pod restart. Fine for local dev where migrations re-run in
  seconds. It lives in `k8s/overlays/dev/`, which no other overlay may
  reference.
- **Real partner credentials**: nothing in this stack ever needs them
  — every backend service defaults to the simulated adapter set (see
  `docs/architecture/ARCHITECTURE.md` "Adapter/simulator pattern").
