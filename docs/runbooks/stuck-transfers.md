# Runbook: stuck transfers

Alert: `TransfersStuck` (the watchdog in `transfers` found a running transfer
in one step for longer than that step should take; `borderless_transfers_stuck`
by `status`). The limits are in `backend/services/transfers/internal/stuck`:
quote 2 min, pay-in 5 min, payout 15 min, compliance review 6 h.

A stuck transfer is slow, not lost: the payout step gives up after 2 hours and
the saga refunds the sender, and every other step has its own timeout.

1. **List them.** Back office `ListStuckTransfers` (support, finance, admin):
   transfer, sender, step, time in step, limit. Also in the `transfers` logs
   (`transfer stuck`).
2. **Which step?**
   - *Payout pending*: the partner is slow or silent. Check the rail's status
     (the `payout-success` / `payout-latency` runbooks). If the partner confirms
     it did not pay, the saga refunds on its own at the 2-hour mark.
   - *Compliance review*: it waits for a person. Open holds are in the back office
     (`ListOpenHolds`); release goes through maker-checker.
   - *Pay-in or quote*: usually a dependency down: see the `transfer-api` runbook.
3. **Recover.** Before the recipient is paid, a refund request through the back
   office (maker-checker) stops the transfer and returns the money. After
   the payout has started the saga cannot be cancelled; wait for the partner or
   the 2-hour refund, and tell the sender through support.
4. **Not built yet:** operator actions to retry a payout or switch the payout
   rail on a running transfer. They need a new signal in the workflow, which must
   be added with a workflow version guard (replay safety) and re-recorded
   histories. Until then recovery is refund-before-payout, or wait.
