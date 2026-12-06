# Runbook: Payout latency (`payout-latency`)

Alerts: `PayoutLatencyPage1H`, `PayoutLatencyPage6H`, `PayoutLatencyTicket3D`.
Meaning: more than 5% of payouts take longer than 10 seconds for the partner to answer.

1. Latency by `rail` (`borderless_payout_duration_seconds_bucket`): one slow
   rail is the partner; all rails points to partner-adapters or the network.
2. Traces of slow `InitiatePayout` calls show where the time goes.
3. A slow partner is not yet a failure: transfers still complete. If it
   crosses the call timeout, `payout-success` will follow; tell support early.
