# billpay

Pay a biller in Ethiopia from the wallet: school fees, medical bills, utilities,
airtime, gift vouchers. The sender pays EUR; the biller receives birr. Mobile-facing
gRPC (`BillPayService`, caller = the gateway's `x-user-id`).

## Flow

`ListBillers` → `ConfirmName` (who is on the biller's file) → `QuoteBill` (EUR price,
1% fee, rate) → `PayBill(idempotency_key, max_pay)` → `GetReceipt` / `ListReceipts`.

A payment moves forward one idempotent step at a time, stored in `bill_payments.stage`:

1. PENDING → HELD: wallet debit (key `<id>:hold`). No funds: FAILED `INSUFFICIENT_FUNDS`.
2. HELD → BILLED: the biller is paid (key = payment id). A final decline releases the
   euros (`<id>:release`) and fails with `BILLER_DECLINED`.
3. BILLED → PAID: ledger posting: sender in-flight debit; biller settlement credit and
   fee revenue credit. Balanced by construction.

A timeout from the biller is an **unknown outcome**: the money stays held, the sender
sees PENDING (not an error, so they do not pay twice), and a 30-second sweeper repeats
the step with the same key. It never refunds on an unknown outcome.
`PayBill` refuses (`PRICE_CHANGED`) before anything moves if the repriced amount is
above the `max_pay` the sender saw. A retried key returns the same payment; the same
key for a different payment is `ALREADY_EXISTS`. A voucher code is shown only once PAID.

## Billers

`internal/biller` is the BillerAdapter port. Only a simulated network exists (the
same eight billers the app stub shows). Test references: ending `9999` is declined,
ending `8888` times out once. Prod sets `BILLER_SIMULATION_ALLOWED=false`, so the
service **refuses to start** in production until a real adapter is wired (#85, #92).

## Not done

- A real biller/aggregator adapter (needs a contract), and moving the adapter behind
  partner-adapters with LIVE/SIMULATED modes (#85).
- Compliance screening and the limits engine are **not** applied to bill payments yet;
  that needs a product/compliance decision on how bill pay counts toward limits.
- Reconciliation of biller settlements (the `partner:biller-*` ledger accounts) is not
  wired into the reconciliation service.
- A payment whose biller outcome stays unknown for a long time is logged by the sweeper
  but not alerted or escalated yet.
- The price uses the mid rate from quotes-fx at pay time, not a locked quote.

Tests: `go test ./internal/...` (`BILLPAY_TEST_DATABASE_URL` for the Postgres tests).
