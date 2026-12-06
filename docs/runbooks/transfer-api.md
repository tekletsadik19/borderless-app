# Runbook: Money API availability (`transfer-api`)

Alerts: `TransferApiPage1H`, `TransferApiPage6H`, `TransferApiTicket3D`.
Meaning: transfers, wallet or quotes-fx are returning server errors.

1. **Which service?** Error rate by service and method (the `rpc_service`
   and `rpc_method` labels on `rpc_server_duration_milliseconds_count`).
2. **A trace.** Every gRPC response carries `x-trace-id`; a failing call's
   trace shows the slow or failing downstream (ledger, compliance, a partner).
3. **Recent change?** `kubectl -n borderless rollout history deploy/<service>`;
   roll back with `kubectl -n borderless rollout undo deploy/<service>` if it
   started with a deploy (migrations are forward-only: check before undoing one
   that ran a migration).
4. **Dependencies.** Database reachable? Temporal reachable (transfers)?
   Compliance failing closed makes transfers fail: see its logs for
   `compliance:` errors (screening lists stale, monitoring or limits unable to
   read).
5. **Tell people.** If senders cannot send, say so in the status channel.
