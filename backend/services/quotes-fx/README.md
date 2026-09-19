# quotes-fx

The sole source of exchange rates and quotes — every fee and rate the
sender ever sees is computed here, once. See
`docs/architecture/ARCHITECTURE.md` and
[GitHub issue #11](https://github.com/tekletsadik19/borderless-app/issues/11).

## Status

`GetQuote` and `LockRate` are implemented and tested.

## Layout

```
internal/quotes/      domain logic, no DB dependency:
  Compute()             pure fee/receive-amount calculation (fee
                       deducted from the send amount in EUR, then the
                       remainder converted — never a hidden markup
                       folded into the rate)
  Service                GetQuote persists a fresh, unlocked quote
                       valid for 60s; LockRate extends a still-valid
                       quote to 15 minutes and marks it locked. A
                       locked quote's rate/fee/receive-amount are a
                       snapshot — they never change even if the
                       underlying rate moves before the lock expires
                       (unit-tested explicitly).
internal/postgres/
  migrations/*.sql       rates (one admin-settable row per currency
                       pair, seeded with an initial EUR/ETB rate) and
                       quotes (the snapshot + locked/expires_at state)
  rate_store.go           quotes.RateSource implementation + UpdateRate
  quote_store.go          quotes.Store implementation. Lock is a single
                       conditional UPDATE (WHERE expires_at > now()),
                       not a read-then-write, so a quote can't be
                       locked past its own expiry in a race.
internal/server/        gRPC surface over internal/quotes.Service
```

## Why the rate is admin-settable, not a live market-data feed

This issue's scope is the quote/lock mechanics, not a market-data
integration. `rates` is a one-row-per-pair table anyone with DB access
can update (`RateStore.UpdateRate`, no RPC yet); wiring in a real feed
later is a change to what calls `UpdateRate` and how often, not to the
schema or to `internal/quotes`' logic.

## Known gap for issue #12 (real transfer saga)

`quotes.v1` has no RPC to fetch a previously created/locked quote's
amounts by ID — only `LockRate`, which confirms the lock but doesn't
return `send_amount`/`fee`/`receive_amount`. The `transfers` saga will
need those figures once its `ReserveQuote` activity becomes real (see
`backend/services/transfers/internal/saga`). That likely means adding
a `GetLockedQuote` RPC — a proto change, not a logic change, since
`internal/quotes.Store.Get` already returns everything needed.

## Running the tests

Unit tests (no database needed):

```
go test ./internal/quotes/...
```

Integration tests need a real Postgres:

```
docker run -d --name qfx-pg-dev -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=quotes_fx -p 5436:5432 postgres:16-alpine

QUOTES_FX_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5436/quotes_fx?sslmode=disable" \
  go test ./...

docker rm -f qfx-pg-dev
```

## Running the service locally

```
export DATABASE_URL="postgres://postgres:postgres@localhost:5436/quotes_fx?sslmode=disable"
go run .
grpcurl -plaintext -d '{"send_amount": {"currency_code": "EUR", "minor_units": 20000}}' \
  localhost:8080 borderless.quotes.v1.QuotesService/GetQuote
```

## Known accepted vulnerability

Same as `backend/services/transfers` and `backend/services/partner-adapters`
— `govulncheck` flags `GO-2026-6443` (grpc-go server panic) with no
stable fix released yet. See `backend/services/transfers/README.md`
for the full note.
