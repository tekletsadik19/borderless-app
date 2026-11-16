# compliance

A rule-based check the transfer saga runs before releasing funds:
amount thresholds and velocity limits, producing either an approval or
a hold with a plain-language reason and ETA the sender sees. See
`docs/architecture/ARCHITECTURE.md` and
[GitHub issue #13](https://github.com/tekletsadik19/borderless-app/issues/13).

## Status

`CheckTransfer`, `ClearHold`, and `GetHoldStatus` are implemented and
tested.

## This is not real AML/KYC

Real identity verification is a separate, later vendor integration
(Sumsub — see `docs/architecture/ARCHITECTURE.md` "KYC vendor" and
`backend/libs/adapters.IdentityVerificationPort`). This service only
ever applies two simple, hardcoded rules:

- **Amount threshold** (`AmountThresholdMinorUnits`, 1,000.00 in a
  2-decimal currency): a single transfer above this is held,
  regardless of history.
- **Velocity** (`VelocityMaxCount` transfers or
  `VelocityMaxTotalMinorUnits` cumulative amount within
  `VelocityWindow`, 24h): too much recent activity holds a transfer
  even if it's individually small.

Both are Go constants in `internal/compliance/compliance.go`, not
configurable at runtime yet — a real rules engine (configurable
thresholds, more rule types, real risk scoring) is later work once
this stub has proven the plumbing (the transfer saga pausing on a
hold, the sender seeing a plain-language status, an operator clearing
it) actually works end to end.

## Layout

```
internal/compliance/   domain logic, no DB dependency:
  evaluate()              pure rule evaluation (amount threshold, then
                        velocity count, then velocity total — first
                        rule that trips wins, each with its own
                        plain-language reason)
  Service                 CheckTransfer records every check (approved
                        or held, for future velocity math) and creates
                        a Hold row when held; ClearHold atomically
                        moves a hold from HELD to APPROVED.
internal/postgres/
  migrations/*.sql        transfer_checks (every check, the audit
                        trail + velocity source), holds, and
                        hold_decisions (the one decision that released
                        a hold). All three are append-only: the
                        database rejects UPDATE and DELETE.
  store.go                 compliance.Store implementation. ClearHold
                        inserts the hold's decision row; its primary
                        key (hold_id) means a hold can't be cleared
                        twice, and the hold row itself never changes.
internal/server/         gRPC surface over internal/compliance.Service
```

## Operator access to ClearHold

`ClearHold` takes a free-text `cleared_by` identifier with no real
operator authentication or authorization yet — anyone who can reach
this gRPC service can clear any hold. Fine for a Phase 2 stub nothing
depends on for real money movement yet; needs real operator auth
before this is exposed beyond internal tooling. The ops control panel
(issue #10) is the intended caller once it exists.

## Running the tests

Unit tests (no database needed):

```
go test ./internal/compliance/...
```

Integration tests need a real Postgres:

```
docker run -d --name comp-pg-dev -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=compliance -p 5437:5432 postgres:16-alpine

COMPLIANCE_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5437/compliance?sslmode=disable" \
  go test ./...

docker rm -f comp-pg-dev
```

## Running the service locally

```
export DATABASE_URL="postgres://postgres:postgres@localhost:5437/compliance?sslmode=disable"
go run .
grpcurl -plaintext -d '{"transfer_id": "t1", "user_id": "user1", "amount": {"currency_code": "EUR", "minor_units": 150000}}' \
  localhost:8080 borderless.compliance.v1.ComplianceService/CheckTransfer
```

## Known accepted vulnerability

Same as the other Go-gRPC services in this repo — `govulncheck` flags
`GO-2026-6443` (grpc-go server panic) with no stable fix released yet.
See `backend/services/transfers/README.md` for the full note.
