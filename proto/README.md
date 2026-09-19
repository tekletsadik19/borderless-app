# proto

Source of truth for every API contract in the system: mobile↔backend
(via Connect) and service↔service (via gRPC). See
`docs/architecture/ARCHITECTURE.md` "API contracts".

**Status: core Month-1 contracts defined** — `common`, `identity`,
`quotes`, `recipients`, `transfers` (see `borderless/`). Still to
write: `ledger`, `compliance`, `billpay`, `chat` (Wave 2 / later Month
1-2 per `docs/architecture/ARCHITECTURE.md` "Phased Build Sequence").

## Conventions

- All packages live under `borderless/<domain>/v1/...`, matching
  buf's `PACKAGE_DIRECTORY_MATCH` lint rule (package
  `borderless.<domain>.v1` must sit in directory
  `borderless/<domain>/v1/`) — `buf lint` enforces this in CI.
- One directory per bounded context (`identity/`, `transfers/`,
  `ledger/`, ...), matching `backend/services/*` where there's a 1:1
  service owner.
- Every RPC has its own, unique request and response message — never
  share a response type across two RPCs, even when the fields would be
  identical (buf's `RPC_REQUEST_RESPONSE_UNIQUE` rule; wrap a shared
  value type like `identity.v1.AuthSession` inside each RPC's own
  response instead).
- Versioned packages (`identity.v1`, `transfers.v1`) from the start —
  breaking changes bump to `v2` rather than mutating `v1` in place.
- Additive-only changes within a version: new fields get new numbers,
  nothing is renumbered or removed. `buf breaking` (see
  `.github/workflows/proto-ci.yml`) enforces this in CI.
- Money fields are `int64` minor units + a currency string, never
  `float`/`double` — matches the ledger's invariant.

## Generating code

Requires [buf](https://buf.build) — installed in this environment via
`go install github.com/bufbuild/buf/cmd/buf@latest`; `brew install
bufbuild/buf/buf` works equally well:

```
cd proto
buf lint
buf build   # validates the whole module resolves, no output written
buf generate
```

Output lands in `proto/gen/` (git-ignored — generated code is never
committed, it's produced by CI and by each app's build).
