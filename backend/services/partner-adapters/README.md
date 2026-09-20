# partner-adapters

Owns every external partner integration (SEPA, cards, telebirr,
M-Pesa, Kacha, Yaya, KYC vendor, Ethiopian bank) behind the
`PayInAdapter`/`PayoutAdapter`/`IdentityVerificationPort`/`BillerAdapter`
interfaces in `backend/libs/adapters`. No other service imports a
partner SDK directly. See
`docs/architecture/ARCHITECTURE.md` "Adapter/simulator pattern" and
[GitHub issue #9](https://github.com/tekletsadik19/borderless-app/issues/9).

## Status

Pay-in and payout are implemented and tested — simulated only (see
below). KYC and bill-pay adapters aren't built yet.

Every capability defaults to a simulated implementation. The registry
resolves a `(capability, partner_id) -> mode` mapping and the mode is
already checked on every call, but `LIVE_SANDBOX`/`LIVE_PROD` real
adapters don't exist yet — that's later work, once a partner contract
and sandbox credentials exist. Wiring one in changes only the
dispatch inside `internal/server`, not the gRPC surface or the
registry.

## Layout

```
internal/registry/     Registry.Mode / Registry.Scenario — resolution
                        logic only, no DB dependency (unit-tested
                        against a fake Store)
internal/simulated/     the only adapters that exist today.
                        Configurable latency (DefaultLatency: 200ms-1.5s),
                        a 2% baseline failure rate, and three named
                        scenarios the ops control panel (issue #10)
                        forces via a scenario_overrides row:
                          DOWN      - immediate failure, partner unreachable
                          DECLINED  - business decline
                          DELAYED   - 6x latency, then succeeds
                        An unrecognized scenario string fails safe
                        (treated as DOWN), so a control-panel typo
                        can't accidentally make a partner look healthy.
internal/postgres/
  migrations/*.sql       adapter_registry, scenario_overrides,
                        pay_in_transactions, payout_transactions
  registry_store.go       registry.Store implementation
  transactions_store.go    persists every attempt so GetPayInStatus/
                        GetPayoutStatus read a durable record rather
                        than re-calling the (synchronous) simulated
                        adapter
internal/server/        gRPC surface: resolves mode, calls the
                        simulated adapter, persists the result, maps
                        it onto the wire types
```

## Why pay-in/payout resolve synchronously here, not via async Kafka callback

The architecture doc describes simulated adapters emulating a
partner's async callback via a delayed Kafka event. This
implementation instead resolves `InitiatePayIn`/`InitiatePayout`
synchronously (after simulated latency) and persists a terminal status
immediately. `GetPayInStatus`/`GetPayoutStatus` still exist as a
proper read path — they just always return an already-terminal
status today. This satisfies issue #9's stated acceptance criteria
(realistic latency, configurable failure scenarios, `simulated: true`
end-to-end) without requiring a running Kafka/Redpanda for every test
run. Moving pay-in/payout to genuinely async (`PENDING` immediately,
terminal status delivered later via `backend/libs/outbox` + Kafka) is
a reasonable follow-up once the `transfers` saga actually needs to
observe a `PENDING` state, but isn't needed yet.

## Ops control panel

Force a named partner scenario without SQL or code: open
`http://localhost:8090` (Tilt forwards it), enter the admin token, pick
a partner, the step (pay-in or payout), what should happen (partner
down, declined, or very slow), and for how long. It ends by itself when
the time is up, or immediately with "Stop now". Optionally limit it to
one transfer (pay-in) or recipient (payout).

It is a small JSON API + embedded page (`internal/ops`) writing the same
`scenario_overrides` table the simulated adapters read, on its own port
(`OPS_PORT`, default 8090). It is off unless `OPS_ADMIN_TOKEN` (16+
chars) is set; every API call needs `Authorization: Bearer <token>`.
Overrides are capped at 24h and kept (expired) as an audit trail.
Not covered yet: "next N transactions" limits, and compliance-hold
forcing (owned by the compliance service).

## Running the tests

Unit tests (no database needed):

```
go test ./internal/registry/... ./internal/simulated/...
```

Integration tests need a real Postgres:

```
docker run -d --name pa-pg-dev -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=partner_adapters -p 5435:5432 postgres:16-alpine

PARTNER_ADAPTERS_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5435/partner_adapters?sslmode=disable" \
  go test ./...

docker rm -f pa-pg-dev
```

## Running the service locally

```
export DATABASE_URL="postgres://postgres:postgres@localhost:5435/partner_adapters?sslmode=disable"
go run .
grpcurl -plaintext localhost:8080 list
```

Force a scenario directly (until issue #10's ops control panel UI
exists):

```sql
INSERT INTO scenario_overrides (id, capability, partner_id, target_ref, scenario, expires_at)
VALUES (gen_random_uuid(), 'PAYOUT', 'telebirr', '*', 'DOWN', now() + interval '5 minutes');
```

Then any `InitiatePayout` with `partner_id: "telebirr"` fails with
`failure_reason: "PARTNER_UNREACHABLE"` until the row expires — other
partners (e.g. `mpesa`) are unaffected, proving the registry resolves
per-partner, not globally.

## Known accepted vulnerability

Same as `backend/services/transfers` — `govulncheck` flags
`GO-2026-6443` (grpc-go server panic) with no stable fix released yet.
See that service's README for the full note; the same applies here.
