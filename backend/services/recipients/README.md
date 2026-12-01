# recipients

The sender's saved recipients: who they pay, on which rail, and the name
the payout partner has on record for that account. Serves
`proto/borderless/recipients/v1` (mobile-facing). It never moves money.
See [GitHub issue #58](https://github.com/tekletsadik19/borderless-app/issues/58).

## Rules

- **Accounts are normalized per rail** (`internal/recipients`):
  Ethiopian mobile numbers become the 9-digit subscriber number
  (`+251 911…`, `0911…` and `911…` are one recipient); telebirr numbers
  start with 9, M-Pesa with 7; bank accounts are 8–16 digits plus a bank
  code; cash pickup takes a known agent location ID.
- **The name is checked server-side on add.** The app calls
  `CheckRecipientName` and shows the partner's name; `AddRecipient`
  resolves it again through `partner-adapters` and refuses
  (`FAILED_PRECONDITION name_mismatch`) unless the sender confirmed that
  exact name (case and spacing aside). The partner's spelling is stored.
  Cash pickup has no account, so the declared name is stored as given.
- **Every call is scoped to the caller.** On the mobile front,
  `libs/bearerauth` sets `x-user-id` from the verified token; a sender can
  never see or change another sender's recipients.
- **Nothing is deleted.** Removing a recipient stamps `removed_at`; the
  account and confirmed name can never be changed, even by the schema
  owner (trigger). A removed account can be saved again.
- At most 50 saved recipients per sender.

## Name checks

`partner-adapters` `ResolveAccountName` answers for each payout partner.
Every partner is simulated today: the same number always resolves to the
same person, and numbers ending in `00` are unknown accounts — identical
to the iOS `StubRecipientsClient`. Forcing a partner `DOWN` from the ops
panel makes lookups return `UNAVAILABLE`.

## Not yet

- `transfers` still receives the recipient as `<rail>:<account reference>`
  built by the app, and does not check that the account is one of the
  sender's saved recipients. Resolving the saved recipient server-side is
  a follow-up.
- Beneficiary sanctions screening on add (#68) and payer/payee data for
  the Transfer of Funds Regulation (#69) build on this service.

## Running

```sh
DATABASE_URL=postgres://… PARTNER_ADAPTERS_ADDR=localhost:8080 \
IDENTITY_ADDR=localhost:8090 go run .
```

Tests: `go test ./...`; the repository tests need
`RECIPIENTS_TEST_DATABASE_URL`.
