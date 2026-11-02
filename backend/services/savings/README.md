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

The ledger keeps the book (account type `savings`); this service keeps a
balance table so a withdrawal can be reserved atomically, because the
ledger has no balance query.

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
| `LEDGER_ADDR`, `PARTNER_ADAPTERS_ADDR`, `COMPLIANCE_ADDR` | `ledger:8080`, `partner-adapters:8080`, `compliance:8080` | sibling services |
| `YIELD_PARTNER_ID` | `sim_yield` | which yield partner (simulated until a contract exists) |
| `ALLOW_DEMO_USER` | off | local dev only: use `demo-user` when `x-user-id` is missing. Never set in staging or production. |

## Not built yet

- Family Pot yield: `pot_id` requests return `Unimplemented`. Needs a pot account model in the ledger.
- No wallet-balance check: the ledger has no balance query, so a Wallet → Savings deposit is not checked against wallet funds here. The wallet owner must enforce that before this is live.
- A reconciler for moves stuck `pending` (the partial index is in place) and a daily ledger-vs-partner comparison.
- Persisted partner-side records; the simulated partner keeps balances in memory.
- Events via the outbox (yield summary notification).
