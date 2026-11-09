# wallet

What a user holds in each currency, how it got there, and the moves the app
makes on it. Serves `proto/borderless/wallet/v1` (mobile-facing).

**Nothing here is real money.** Top-ups are collected from a *simulated* bank
or card partner (`partner-adapters`) until a banking or card partner is signed;
responses say `simulated`, so a demo build can label it. When a real partner
replaces the simulator, this service and the app do not change.

## How money moves

The ledger is the book of record. Every move is a balanced double-entry
posting under idempotency keys derived from `(user, reference)`, so a retry
with the same `idempotency_key` never moves money twice. A row in this
service's own `wallet_entries` table is written *after* the posting: it is the
history the app shows, and what recognises a retry. A crash in between is
repaired by the caller's retry, since both writes are idempotent. Reusing a key
for a *different* request is refused (`FAILED_PRECONDITION`), not silently
accepted.

| Move | Ledger postings |
| --- | --- |
| Top-up (bank/card) | collect `amount + fee` from the partner, then: debit `internal:funding`, credit the user's wallet `amount`, credit `internal:topup-fees` `fee`. Card fee is 1% on top, set by the server; bank is free. A declined payment credits nothing and records nothing, so the same key can be retried. |
| Debit (for a transfer) | wallet → the user's own in-flight (`suspense`) account, guarded so it can never overdraw (`INSUFFICIENT_FUNDS`). |
| Refund | in-flight → wallet, guarded: it can return no more than the user has in flight, so a client cannot mint money by refunding without a debit. |
| Convert | per currency: wallet → `internal:fx`, and `internal:fx` → wallet. The server recomputes the amount (0.5% fee, then a stand-in rate to birr) and refuses `to` unless it is within one minor unit (`RATE_MISMATCH`). The rates are simulated until `quotes-fx` serves real ones. |

A user's wallet is the same ledger account the Savings service uses
(`user:<id>`, type `wallet`). **Savings posts its wallet leg itself**, so the app's
wallet client must not post it again: with the real wallet the app's
`moveToSavings` / `returnFromSavings` are deliberate no-ops.

`GetBalances` always lists EUR and USD first (0 for a new user), then any other
currency the user has used, sorted by code.

Savings balances are *not* part of this service's balances; they live in the
Savings service.

## Layout

```
internal/wallet/     domain: rules and orchestration, ports only (unit-tested with in-memory fakes)
internal/postgres/   wallet.Store, migrations, integration tests (WALLET_TEST_DATABASE_URL)
internal/clients/    adapters from the generated gRPC clients (ledger, partner-adapters) to the domain ports
internal/server/     gRPC surface: identity, error mapping
e2e/                 end-to-end test against the compose stack
main.go              wiring, and the mobile HTTP front
```

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres |
| `IDENTITY_ADDR` | unset | identity-auth gRPC address. **Setting it turns on the mobile HTTP front** (Connect over `HTTP_PORT`, default 8081): every call needs `Authorization: Bearer <access token>`, checked with identity-auth, and any client-sent `x-user-id` is discarded. Unset = no HTTP front. |
| `LEDGER_ADDR`, `PARTNER_ADAPTERS_ADDR` | `ledger:8080`, `partner-adapters:8080` | sibling services |
| `ALLOW_DEMO_USER` | off | local dev only: use `demo-user` when `x-user-id` is missing. Never set in staging or production. |

## End-to-end test

With the compose stack up (`docker compose -f backend/docker-compose.yml --profile savings up --build -d`),
`go test -tags e2e -count=1 ./e2e/` signs up a user and drives the Wallet and Savings
services over HTTP the way the app does: auth refusals, bank and card top-ups with the
fee, retries and key reuse, Savings taking its deposit out of the same wallet, debit,
refund (and the refused over-refund), conversion (and the refused made-up rate), history.

## Not built yet

- Savings moves do not appear in wallet history (Savings records them in its own tables).
- Freezing an account stops its sessions in identity-auth; this service has no freeze of its own.
- Rates come from a stand-in table, not `quotes-fx`.
- Real partners: no bank or card partner is signed, so nobody can pay in or out for real.
- The transfers saga does not use this service yet; the app's transfers are still simulated.
