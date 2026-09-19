# transfers

The mobile-facing surface of the transfer saga: a thin gRPC adapter
over a Temporal workflow. See
`docs/architecture/ARCHITECTURE.md` "Transfer saga (Temporal)" and
[GitHub issue #6](https://github.com/tekletsadik19/borderless-app/issues/6).

## Status: Phase 1 skeleton

Every activity in `internal/saga/activities.go` is a logging-only stub
— no real quote, compliance, partner-adapter, or ledger call happens
yet. What's real and tested:

- The saga's shape: `ReserveQuote → RunComplianceCheck → InitiatePayIn
  → PostLedgerEntry(payIn) → InitiatePayout → PostLedgerEntry(payout)
  → EmitTransferCompletedEvent`, exactly as specified in
  `docs/architecture/ARCHITECTURE.md`.
- The compensation path: any failure once pay-in has settled runs
  `RefundPayIn → PostReversalLedgerEntry → EmitTransferFailedEvent`
  instead of surfacing a bare error.
- `CreateTransfer` starts a real Temporal workflow execution, visible
  via `temporal workflow show` or the Temporal Web UI.
- Idempotency: the workflow ID is derived from the request's
  `idempotency_key` with `WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE`,
  so a retried `CreateTransfer` call — even after the original
  transfer has already completed — reads back the original result
  instead of starting a second, independent transfer.
- `GetTransfer` and `StreamTransferStatus` query/poll the workflow's
  query handler for live status, already mapped to the same
  `plain_language_status` / `plain_language_detail` fields
  `transfers.v1.Transfer` defines.

Phase 2 (issue #12) replaces each activity's body with a real call
into `quotes-fx`, `compliance`, `partner-adapters`, and `ledger` — the
workflow's shape and this service's gRPC surface should not need to
change.

## Layout

```
internal/saga/
  types.go        Input, State, Status — this package's own types,
                   independent of the proto layer (internal/server
                   maps between the two)
  activities.go    the 10 saga steps (7 forward + 3 compensation), all
                   logging-only stubs at this stage
  workflow.go      TransferWorkflow: runs the 7 steps in order, drives
                   the compensation path on failure, exposes a
                   "getState" query handler
  workflow_test.go unit tests via go.temporal.io/sdk/testsuite —
                   success path, failure before pay-in (no
                   compensation), failure after pay-in (compensation
                   runs, with retries exercised), and query-while-running
internal/server/
  server.go        transfersv1.TransfersServiceServer: CreateTransfer,
                   GetTransfer, StreamTransferStatus implemented;
                   ListTransfers/CancelTransfer/RequestRefund still
                   return Unimplemented (embedded
                   UnimplementedTransfersServiceServer) — out of this
                   issue's scope
```

## Running locally

Needs a Temporal server. Easiest local option, the Temporal CLI's dev
server (`brew install temporal`):

```
temporal server start-dev --port 7233 --ui-port 8233
```

Then, in this directory:

```
go run .
```

Exercise it with `grpcurl` (gRPC reflection is enabled):

```
grpcurl -plaintext -d '{"idempotency_key": "test-1", "quote_id": "q1", "recipient_id": "r1", "purpose": "family support"}' \
  localhost:8080 borderless.transfers.v1.TransfersService/CreateTransfer

grpcurl -plaintext -d '{"transfer_id": "transfer-test-1"}' \
  localhost:8080 borderless.transfers.v1.TransfersService/GetTransfer

# Watch it live (terminates once the transfer reaches a terminal state):
grpcurl -plaintext -d '{"transfer_id": "transfer-test-1"}' \
  localhost:8080 borderless.transfers.v1.TransfersService/StreamTransferStatus
```

Or check the workflow directly: `temporal workflow show --workflow-id
transfer-test-1`.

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
