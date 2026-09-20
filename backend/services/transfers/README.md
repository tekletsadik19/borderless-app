# transfers

The mobile-facing surface of the transfer saga: a thin gRPC adapter
over a Temporal workflow. See
`docs/architecture/ARCHITECTURE.md` "Transfer saga (Temporal)" and
[GitHub issue #6](https://github.com/tekletsadik19/borderless-app/issues/6).

## Status: real saga against simulated partners (Phase 2, issue #12)

Every money-moving step makes a real call; nothing is stubbed except
the pieces that have no counterpart yet (see "Still stubs" below).

```
1 ReserveQuote        quotes-fx  GetLockedQuote   (fails if not locked/expired)
2 RunComplianceCheck  compliance CheckTransfer    (a HOLD pauses the saga,
                                                   polling GetHoldStatus every
                                                   30s, up to 12h, until an
                                                   operator ClearHolds it)
3 InitiatePayIn       partner-adapters InitiatePayIn   (EUR, sepa_demo_bank)
4 PostLedgerEntryPayIn ledger PostEntries  sender debit = settlement (net) + fee
5 InitiatePayout      partner-adapters InitiatePayout  (ETB, recipient's rail)
6 PostLedgerEntryPayout ledger PostEntries EUR and ETB legs, each balanced
7 EmitTransferCompletedEvent                       (stub)
```

**Compensation** runs on any failure after money was collected, and
only undoes what actually happened: if the pay-in was collected it is
refunded; if (and only if) the pay-in was booked in the ledger, the
exact inverse entries are posted (the ledger is append-only, so a
reversal is new offsetting entries, never an edit). A pay-in declined
before collection needs no compensation. If compensation itself fails
the transfer is surfaced as needing manual intervention, never swallowed.

**Idempotency** is threaded end to end: the workflow ID derives from
the request's idempotency key; every partner call uses
`<transfer>:partner:payin|payout`; every ledger entry uses
`<transfer>:<phase>:<leg>`, with account and transaction UUIDs derived
deterministically, so a retried activity re-posts identical keys and the
ledger dedupes it. Business outcomes (declined, quote expired) are
non-retryable Temporal errors; transport errors are retried.

### Still stubs

- `EmitTransferCompletedEvent` / `EmitTransferFailedEvent`: nothing
  consumes the events yet (chat and notifications don't exist).
- `RefundPayIn`: partner-adapters has no refund RPC, so the partner-side
  refund can't be requested. The ledger reversal is real.

### Stand-ins until other services exist

- **Sender identity**: read from the `x-user-id` gRPC metadata header,
  defaulting to `demo-user`, until identity-auth (issue #14) issues
  real sessions. Compliance velocity is per this ID.
- **Recipient**: `recipient_id` is `"<partner>:<account_ref>"`, e.g.
  `telebirr:+251911000000`, until a recipients service resolves saved
  recipients to a rail and account.

## Layout

```
internal/saga/
  types.go          Input, State, Status, plus the domain types the
                     activities exchange (Quote, ComplianceCheck, ...)
  clients.go        the four interfaces the saga talks through — it
                     never imports the proto layer
  activities.go     the saga steps
  ledgerplan.go     PURE functions that build each phase's ledger
                     entries; unit-tested to balance per currency and
                     for the reversal to offset the pay-in exactly
  workflow.go       TransferWorkflow + compensation + hold waiting
internal/clients/   gRPC adapters implementing those interfaces
internal/server/    transfersv1.TransfersServiceServer
```

Tests: workflow behaviour (happy path, quote unavailable, hold then
clear, hold never clears, pay-in declined, payout fails → full
compensation, ledger fails → refund with nothing to reverse,
compensation itself failing) via Temporal's in-process test
environment with mocked activities; activity behaviour (retryable vs
non-retryable, correct partner/amount, ledger keys stable across
retries) via fake clients.

## Running locally

The saga needs Temporal plus all four services it calls, so the
practical way to run it is the whole platform: `tilt up` (see
`backend/infra/tilt/README.md`), then port-forward `quotes-fx` (8084),
`transfers` (8082) and `compliance` (8085):

```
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
