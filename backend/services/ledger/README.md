# ledger

The financial system of record: an append-only, double-entry ledger.
Every euro in and birr out is recorded as a matched debit/credit pair;
amounts are always integers in minor units, never floats. See
`docs/architecture/ARCHITECTURE.md` "Ledger" and "Idempotency", and
[GitHub issue #5](https://github.com/tekletsadik19/borderless-app/issues/5).

## Status

Schema, invariants, and the domain/repository layer are implemented
and tested, and served over gRPC (`proto/borderless/ledger/v1`):
`EnsureAccount` (idempotent get-or-create by owner/currency/type,
backed by a unique index) and `PostEntries` (atomic, balanced per
currency, idempotent per entry key). Internal service-to-service API
only, called by the `transfers` saga; never exposed to mobile clients.

## Layout

```
migrations/                 (embedded via internal/postgres, see below)
internal/server/            gRPC surface over internal/ledger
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
grpcurl -plaintext localhost:8080 list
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

## Known accepted vulnerability

Now that the ledger serves gRPC, it inherits the same advisory as the
other gRPC services — `govulncheck` flags `GO-2026-6443` (grpc-go server
panic) with no stable fix released yet. See
`backend/services/transfers/README.md` for the full note.

## Invariant checks and the daily trial balance

The write path refuses bad postings (balanced-transaction trigger, funds
check under a row lock, append-only entries). `internal/checks` keeps
proving that held, every `LEDGER_CHECKS_INTERVAL` (default `15m`, `0`
turns it off). Every replica runs it; an advisory lock lets one work at a
time. It reports, as `"ledger invariant violated"` at error level with a
`check` field (what alerting matches on):

| `check` | Meaning |
|---|---|
| `unbalanced_transaction` | a transaction's entries do not net to zero in some currency |
| `negative_customer_balance` | a user's wallet, savings or in-flight account is below zero |
| `stale_hold` | money in a sender's in-flight account with no movement for 25h — a transfer that neither settled nor gave the money back |
| `currency_imbalance` | total debits and credits differ for a currency |

Each run also writes yesterday's (UTC) **trial balance** to
`trial_balances` — debits, credits and entry count per currency, owner
type and account type — once. A written day can never be changed.
