# ledger

The financial system of record: an append-only, double-entry ledger.
Every euro in and birr out is recorded as a matched debit/credit pair;
amounts are always integers in minor units, never floats. See
`docs/architecture/ARCHITECTURE.md` "Ledger" and "Idempotency", and
[GitHub issue #5](https://github.com/tekletsadik19/borderless-app/issues/5).

## Status

Schema, invariants, and the Go domain/repository layer are implemented
and tested. Not yet exposed over gRPC — `proto/borderless/ledger/v1`
doesn't exist yet, so other services can't call this one remotely yet.
`main.go` currently only connects to Postgres, applies migrations, and
serves `/healthz`.

## Layout

```
migrations/                 (embedded via internal/postgres, see below)
internal/ledger/            domain types + validation, no DB dependency
  ledger.go                 Ledger.Post: validates entries balance to zero
                             per currency before any DB round trip
  ledger_test.go             unit tests against an in-memory fake Repository
internal/postgres/
  migrations/*.sql            accounts + ledger_entries schema, plus a
                             deferred constraint trigger that rejects any
                             transaction_id whose entries don't net to
                             zero per currency (defense in depth: the
                             same invariant internal/ledger already checks
                             in Go)
  postgres.go                connection pool + migration runner (golang-migrate,
                             embedded SQL via go:embed)
  repository.go               ledger.Repository implementation: batched
                             inserts, ON CONFLICT (idempotency_key,
                             account_id) DO NOTHING makes a retried post
                             a no-op instead of a duplicate or an error
  repository_test.go          integration tests against a real Postgres,
                             skipped unless LEDGER_TEST_DATABASE_URL is set
```

## Running the tests

Unit tests (no database needed):

```
go test ./internal/ledger/...
```

Integration tests need a real Postgres. Until `backend/infra/tilt`
(issue #3) exists, use a throwaway container:

```
docker run -d --name borderless-pg-dev \
  -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=ledger \
  -p 5433:5432 postgres:16-alpine

LEDGER_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5433/ledger?sslmode=disable" \
  go test ./...

docker rm -f borderless-pg-dev
```

## Running the service locally

```
export DATABASE_URL="postgres://postgres:postgres@localhost:5433/ledger?sslmode=disable"
go run .
curl localhost:8080/healthz
```

## Design notes

- **Why both a signed balance check in Go and a DB trigger?** The Go
  check in `internal/ledger.Ledger.Post` gives a caller an immediate,
  specific `ErrUnbalancedTransaction` instead of a raw Postgres
  constraint-violation error, and avoids a network round trip for an
  obviously-broken request. The deferred constraint trigger in
  `migrations/0001_init.up.sql` is the backstop against a bug in that
  Go validation, or against a future code path that writes to
  `ledger_entries` without going through `Ledger.Post` — a financial
  system of record should not rely on application code being bug-free
  as its only line of defense.
- **Why `ON CONFLICT DO NOTHING` instead of erroring on a duplicate
  idempotency key?** A retried request (client timeout, Temporal
  activity retry) must be able to safely resend the exact same entries
  and get the same successful result, not an error it has to
  special-case.
