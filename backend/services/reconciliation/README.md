# reconciliation

Proves, per payout partner and value date (UTC), that three independent
records of every payout agree, and keeps the evidence. See
[GitHub issue #59](https://github.com/tekletsadik19/borderless-app/issues/59).

| Record | Source |
|---|---|
| What the partner says it paid | `partner-adapters` `GetPayoutStatement` (the partner's daily statement; raw bytes kept) |
| What we told the partner to pay | `partner-adapters` `ListPayouts` |
| What we booked | `ledger` `ListEntries`: the `<transfer>:payout:partner-credit` legs on the partner's settlement account |

## Matching (`internal/recon`)

Records are paired strongest key first and the rule is recorded
(`matched_by`): the transfer ID the partner echoes back, else the
partner's own reference matched to our payout ID. Every payout ends up:

- **MATCHED** — all three agree.
- **PENDING** — legitimately not there yet: not on a statement within 48h
  of instructing, or not booked within 25h (the saga's booking retries).
  Pending items don't count against the match rate; the scheduler reruns
  the day 6h later.
- **BREAK**, with a reason: `AMOUNT_MISMATCH`, `NOT_ON_STATEMENT`
  (instructed, never reported), `NOT_BOOKED` (paid, not in the ledger),
  `UNEXPECTED_ON_STATEMENT` (paid something we never instructed, or
  something we recorded as failed), `DUPLICATE_ON_STATEMENT`.

## Evidence and exceptions

Runs, the raw statement (with its SHA-256), items and resolutions are
write-once (triggers). A rerun is a new run; the latest run per
(partner, value date) is the answer, and only its breaks are open
exceptions. `ResolveException` records who resolved a break and how; the
break itself never changes. Each resolution is also written to the
`audit` service (`reconciliation.exception.resolved`, at `AUDIT_ADDR`),
fail-closed: if the audit record cannot be stored, nothing is resolved
and the caller gets `UNAVAILABLE`. Every break is logged as
`"reconciliation break"` (what alerting matches on) and every run logs
its match rate.

## Running

The service reconciles yesterday and the day before for every partner in
`RECON_PARTNERS` (default: all launch rails) every `RECON_EVERY` (default
`1h`, `0` disables), one replica at a time. Internal gRPC only:

```sh
grpcurl -plaintext -d '{"partner_id":"telebirr","value_date":"2026-12-01"}' \
  localhost:8087 borderless.reconciliation.v1.ReconciliationService/RunReconciliation
```

Partners are simulated: force disagreements from the ops panel with
capability `STATEMENT` and scenario `MISSING`, `AMOUNT_MISMATCH`,
`DUPLICATE` (target a transfer ID) or `UNEXPECTED` (target `*`).
