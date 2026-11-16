# savings

Lets a user move money between Wallet and Savings and earn a variable
yield on it. Product spec: the "Borderless Savings: Plan and Feature
Spec" doc. Serves `proto/borderless/savings/v1` (mobile-facing, via the
api-gateway).

## How money moves

Every move is recorded `pending` first, then finishes `settled` or
`failed`. Every step below it is idempotent under the move's ID, so a
retry with the same idempotency key resumes a crashed move and never
moves money twice.

| Move | Steps |
| --- | --- |
| Deposit | screen (compliance) → ledger: wallet → savings → partner `DepositYield` → settle. If the partner refuses, an offsetting ledger posting undoes the first. |
| Withdraw | reserve the amount from the balance (row lock) → screen → partner `RedeemYield` → ledger: savings → wallet → settle. If the partner refuses, the reservation is released. |
| Daily yield | `floor(balance × annual_bps / 10000 / 365)`, booked as internal `yield-income` → savings, once per account per day (unique `(account_id, credit_date)`). Runs at startup and hourly; safe to re-run. |

The ledger keeps the book (account type `savings`); this service keeps
its own record so a withdrawal can be reserved atomically, because the
ledger has no balance query. That record is append-only facts — moves,
each move's one outcome, and yield credits — and the balance is derived
from them (`savings_account_balances`), never stored or edited. The
database rejects `UPDATE`/`DELETE` on those tables and refuses a
withdrawal the balance cannot cover. The wallet-funds check is done by the ledger
posting itself (`WALLET_FUNDS_CHECK`). `RecoverPending` resumes moves stuck
`pending` every 5 minutes and `Reconcile` compares what users are owed with
what the partner holds, logging drift at error level.

## Layout

```
internal/savings/    domain: rules and orchestration, ports only (unit-tested with in-memory fakes)
internal/postgres/   Repository, migrations, integration tests (SAVINGS_TEST_DATABASE_URL)
internal/clients/    adapters from the generated gRPC clients to the domain ports
internal/server/     gRPC surface: identity, error mapping
main.go              wiring and the accrual loop
```

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres |
| `WALLET_FUNDS_CHECK` | on | a deposit fails `INSUFFICIENT_FUNDS` when the ledger wallet cannot cover it; `off` only where wallets are not ledger-funded (local dev) |
| `IDENTITY_ADDR` | unset | identity-auth gRPC address. **Setting it turns on the mobile HTTP front** (Connect over `HTTP_PORT`, default 8081): every call needs `Authorization: Bearer <access token>`, checked with identity-auth, and any client-sent `x-user-id` is discarded. Unset = no HTTP front. |
| `LEDGER_ADDR`, `PARTNER_ADAPTERS_ADDR`, `COMPLIANCE_ADDR` | `ledger:8080`, `partner-adapters:8080`, `compliance:8080` | sibling services |
| `YIELD_PARTNER_ID` | `sim_yield` | which yield partner (simulated until a contract exists) |
| `ALLOW_DEMO_USER` | off | local dev only: use `demo-user` when `x-user-id` is missing. Never set in staging or production. |

## End-to-end test

With the compose stack up (`docker compose -f backend/docker-compose.yml --profile savings up --build -d`), `go test -tags e2e -count=1 ./e2e/` signs up a user, funds their wallet through the wallet service, and drives Savings over HTTP the way the app does: auth refusals, deposit, idempotent retry, withdrawal, over-withdrawal, and a spoofed `x-user-id`. An existing Postgres volume needs the extra databases created once (`backend/infra/dev/create-databases.sql`).

## Not built yet

- Family Pot yield: `pot_id` requests return `Unimplemented`. Needs a pot account model in the ledger.
- Persisted partner-side records; the simulated partner keeps balances in memory.
- Events via the outbox (yield summary notification).
