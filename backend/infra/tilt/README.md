# backend/infra/tilt

**Status: not yet implemented.**

Will hold the `Tiltfile` and `kind` cluster config that bring up the
entire simulated platform on a laptop with `tilt up` — Postgres,
Redpanda, Temporal dev server, Redis, and every `backend/services/*`
running its simulated adapter set by default.

See `docs/architecture/ARCHITECTURE.md` "Local dev environment
strategy" for why Tilt+kind was chosen over docker-compose (parity
with the real GKE/Linkerd-mTLS target environment), and "Phased Build
Sequence" Month 1 for when this lands.

Prerequisites once this is built: `brew install tilt-dev/tap/tilt
kind`.
