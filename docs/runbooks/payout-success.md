# Runbook: Payout success (`payout-success`)

Alerts: `PayoutSuccessPage1H`, `PayoutSuccessPage6H`, `PayoutSuccessTicket3D`.
Meaning: payout partners are refusing or failing payouts. Senders' money is
refunded by the saga on a failed payout, but they are not getting through.

1. **Which rail?** `borderless_payout_duration_seconds_count` by `rail` and
   `outcome`. One rail failing is a partner problem; all rails is ours.
2. **`error` or `refused`?** `error` means the call to partner-adapters failed
   (network, adapter down); `refused` means the partner said no. Failure codes
   are in the partner-adapters logs (`MISSING_INFORMATION` is our data,
   `PARTNER_UNREACHABLE` theirs).
3. **Partner status.** Check the partner's status page and contact. If a rail
   is down, say so to support and, when promoted modes exist (#85), switch it
   off so senders are told up front instead of failing.
4. **Refunds.** Confirm failed transfers were refunded (reconciliation's daily
   payout check lists mismatches; the ledger trial balance must be zero).
