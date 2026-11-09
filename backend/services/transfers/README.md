# transfers

The mobile-facing surface of the transfer saga: a thin gRPC adapter
over a Temporal workflow. See
`docs/architecture/ARCHITECTURE.md` "Transfer saga (Temporal)" and
[GitHub issue #6](https://github.com/tekletsadik19/borderless-app/issues/6).

## Status: real saga, paid from the wallet, against simulated partners

Every money-moving step makes a real call. The sender's money comes from
their **wallet** (the same ledger account Savings and top-ups use), never from
a bank at the moment of sending: top up first, then send.

```
1 ReserveQuote         quotes-fx   GetLockedQuote   (fails if not locked/expired)
2 RunComplianceCheck   compliance  CheckTransfer    (a HOLD pauses the saga,
                                                     polling GetHoldStatus every
                                                     30s, up to 12h, until an
                                                     operator ClearHolds it)
3 HoldFunds            wallet      Debit            wallet -> the sender's in-flight
                                                     account; guarded, so a balance
                                                     that is too small fails here,
                                                     before anything has moved
4 PostLedgerEntryPayIn ledger      PostEntries      in-flight -> settlement (net) + fee
5 InitiatePayout       partner-adapters InitiatePayout (ETB, recipient's rail)
6 PostLedgerEntryPayout ledger     PostEntries      EUR and ETB legs, each balanced
7 EmitTransferCompletedEvent                        (stub, best effort)
```

**Compensation** runs on any failure *before the recipient is paid*, and only
undoes what happened, in the order the ledger allows: first the exact inverse
of step 4 (if it was posted), which puts the money back in the sender's
in-flight account; then `wallet.Refund`, which returns it to the wallet (the
wallet refuses to return more than is in flight). The ledger is append-only, so
a reversal is new offsetting entries, never an edit. If compensation itself
fails the transfer is surfaced as needing manual intervention, never swallowed.

**The point of no return** is a successful payout. After it the saga only moves
forward: step 6 is retried (idempotently, for up to 24h) and a failure there is
surfaced for a person; the sender is never refunded for money the recipient has,
and a failed announcement (step 7) never fails the transfer.

**Idempotency** is threaded end to end. The workflow ID is
`transfer-<hash of user>-<idempotency key>`: a retry by the same user attaches
to the same workflow, and two users reusing a key get different transfers. Every
wallet call uses `<transfer>:fund:hold|release`, every partner call
`<transfer>:partner:payout`, every ledger entry `<transfer>:<phase>:<leg>`, with
account and transaction UUIDs derived deterministically, so a retried activity
re-posts identical keys and the ledger dedupes it. Business outcomes (not
enough money, declined, quote expired, a guarded debit refused) are
non-retryable Temporal errors; transport errors are retried.

### Mobile front

With `IDENTITY_ADDR` set the service also serves the app over Connect/HTTP
(`HTTP_PORT`, default 8081): every call needs `Authorization: Bearer <token>`,
checked with identity-auth, and the sender is taken from the token (any
client-sent `x-user-id` is discarded). Unset = no HTTP front. Only unary calls
are served, so the app **polls `GetTransfer`** rather than streaming.

A transfer belongs to its sender: `GetTransfer` on someone else's ID answers
`NOT_FOUND`, the same as for one that doesn't exist. `ListTransfers` lists the
caller's own (Temporal visibility, `WorkflowId STARTS_WITH` their prefix).

### Still stubs / gaps

- `EmitTransferCompletedEvent` / `EmitTransferFailedEvent`: nothing consumes
  the events yet (chat and notifications don't exist).
- `CancelTransfer` and `RequestRefund` are not implemented (`UNIMPLEMENTED`);
  the app shows "can no longer be stopped".
- A held transfer cannot be answered by the sender (no endpoint).
- **Recipient**: `recipient_id` is `"<partner>:<account_ref>"`, e.g.
  `telebirr:+251911000000`, until a recipients service resolves saved
  recipients to a rail and account. The app builds it from the rail and account.
- A quote is not bound to the user who got it.
- Only EUR is sent from the wallet today (the quote service quotes EUR to ETB).

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `TEMPORAL_HOST_PORT` | `localhost:7233` | Temporal frontend |
| `QUOTES_FX_ADDR`, `COMPLIANCE_ADDR`, `PARTNER_ADAPTERS_ADDR`, `LEDGER_ADDR`, `WALLET_ADDR` | `<service>:8080` | sibling services (gRPC) |
| `IDENTITY_ADDR` | unset | identity-auth gRPC address. **Setting it turns on the mobile HTTP front** (see above). |
| `ALLOW_DEMO_USER` | off | local dev only: act as `demo-user` when `x-user-id` is missing. Never in staging or production. |

## Layout

```
internal/saga/
  types.go          Input, State, Status, plus the domain types the
                     activities exchange (Quote, ComplianceCheck, ...)
  clients.go        the five interfaces the saga talks through — it
                     never imports the proto layer
  activities.go     the saga steps
  ledgerplan.go     PURE functions that build each phase's ledger
                     entries; unit-tested to balance per currency and
                     for the reversal to offset the pay-in exactly
  workflow.go       TransferWorkflow + compensation + hold waiting
internal/clients/   gRPC adapters implementing those interfaces
internal/server/    transfersv1.TransfersServiceServer
```

End to end (real stack, over HTTP like the app): `cd backend/services/transfers && go test -tags e2e -count=1 ./e2e/`
after `docker compose -f backend/docker-compose.yml --profile savings up --build -d`.

Tests: workflow behaviour (happy path, quote unavailable, hold then
clear, hold never clears, not enough money, payout fails → reverse then
release in that order, ledger fails → release with nothing to reverse,
compensation itself failing, booking fails after the recipient was paid →
never refunds, a failed announcement doesn't fail the transfer) via
Temporal's in-process test environment with mocked activities; activity
behaviour (retryable vs non-retryable, the wallet hold amount and stable
keys, ledger keys stable across retries) via fake clients; the server's
per-user transfer IDs and ownership checks.

## Running locally

The saga needs Temporal plus all four services it calls, so the
practical way to run it is the whole platform: `tilt up` (see
`backend/infra/tilt/README.md`), then port-forward `quotes-fx` (8084),
`transfers` (8082) and `compliance` (8085):

```
# (The docker-compose stack with `--profile savings` is simpler: it runs the
# whole saga on localhost, and the e2e test drives it.)
# 1. quote and lock 200.00 EUR
Q=$(grpcurl -plaintext -d '{"send_amount":{"currency_code":"EUR","minor_units":20000}}' \
  localhost:8084 borderless.quotes.v1.QuotesService/GetQuote | jq -r .quoteId)
grpcurl -plaintext -d "{\"quote_id\":\"$Q\"}" localhost:8084 borderless.quotes.v1.QuotesService/LockRate

# 2. send it (sender comes from x-user-id; recipient is <partner>:<ref>)
grpcurl -plaintext -H 'x-user-id: alice' \
  -d "{\"idempotency_key\":\"demo-1\",\"quote_id\":\"$Q\",\"recipient_id\":\"telebirr:+251911000000\"}" \
  localhost:8082 borderless.transfers.v1.TransfersService/CreateTransfer

# 3. watch it (ends at a terminal state)
grpcurl -plaintext -d '{"transfer_id":"transfer-demo-1"}' \
  localhost:8082 borderless.transfers.v1.TransfersService/StreamTransferStatus
```

Things worth trying, all verified on a live cluster:

- **Compliance hold**: quote 1500.00 EUR (above the 1000.00 review
  threshold). The transfer parks in `STATUS_COMPLIANCE_REVIEW`; clear
  it with compliance's `ClearHold` and the saga resumes within one
  30s poll.
- **Partner failure and compensation**: force a payout failure, e.g.
  `INSERT INTO scenario_overrides (id,capability,partner_id,target_ref,scenario,expires_at)
  VALUES (gen_random_uuid(),'PAYOUT','telebirr','*','DOWN',now()+interval '10 minutes')`
  in the `partner_adapters` database, then send to `telebirr:...`. The
  transfer ends `STATUS_FAILED` ("Your payment has been refunded.") and
  the ledger holds the pay-in entries plus exactly offsetting reversal
  entries. Remember to delete the override afterwards.

## Running the tests

```
go test ./...
```

No external dependency needed — `internal/saga`'s tests use Temporal's
in-process test environment (`testsuite.WorkflowTestSuite`), which
replays the workflow deterministically without a real server.

## Known accepted vulnerability

`govulncheck` flags `GO-2026-6443` (a gRPC-Go server panic on
malformed authority/Host headers) in `google.golang.org/grpc@v1.84.0`.
The fix exists only in a `v1.85.0-dev` pre-release as of this writing
— no stable release contains it yet. Pinning to a dev build is worse
than the known issue (an unreviewed, unstable dependency in a money
service). **Action:** bump to `google.golang.org/grpc` once a stable
`v1.85.0`+ ships; check with `go list -m -versions
google.golang.org/grpc`.
