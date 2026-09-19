# proto

Source of truth for every API contract in the system: mobile↔backend
(via Connect) and service↔service (via gRPC). See
`docs/architecture/ARCHITECTURE.md` "API contracts".

**Status: not yet written.** This is the highest-leverage next step —
see `docs/architecture/ARCHITECTURE.md` "Phased Build Sequence", Month
1: defining `identity`, `quotes`, `transfers`, `recipients` here first
unblocks both the mobile and backend teams to build against generated
stubs before any real service logic exists.

## Conventions

- One directory per bounded context (`identity/`, `transfers/`,
  `ledger/`, ...), matching `backend/services/*` where there's a 1:1
  service owner.
- Versioned packages (`identity.v1`, `transfers.v1`) from the start —
  breaking changes bump to `v2` rather than mutating `v1` in place.
- Additive-only changes within a version: new fields get new numbers,
  nothing is renumbered or removed. `buf breaking` (see
  `.github/workflows/proto-ci.yml`) enforces this in CI.
- Money fields are `int64` minor units + a currency string, never
  `float`/`double` — matches the ledger's invariant.

## Generating code

Requires [buf](https://buf.build) (`brew install bufbuild/buf/buf`,
not yet installed on this machine — see root `README.md`):

```
cd proto
buf lint
buf generate
```

Output lands in `proto/gen/` (git-ignored — generated code is never
committed, it's produced by CI and by each app's build).
