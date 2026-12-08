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
- **Every new recipient is sanctions-screened** (#68). After the insert,
  `AddRecipient` asks compliance (`COMPLIANCE_ADDR`,
  `ScreeningService.ScreenBeneficiary`) about the confirmed name. A hit
  removes the recipient again and refuses with
  `FAILED_PRECONDITION recipient_not_allowed` (deliberately vague: the
  sender must not learn why); compliance being unreachable removes it and
  refuses with `UNAVAILABLE`. A possible match is saved; compliance holds
  every transfer to it until a reviewer clears the case. The flag lives
  in compliance, not here, so this service's schema is unchanged.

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
- Payer/payee data for the Transfer of Funds Regulation (#69) builds on
  this service.
- Removing a recipient does not tell compliance, so it stays in the daily
  sanctions re-screen.

## Running

Production requires `PII_KMS_KEY_NAME`, `PII_REQUIRE_KMS=true`, and `PII_BLIND_INDEX_KEY`; the former is
the service's dedicated Cloud KMS crypto-key resource and production does not
mount a raw KEK. Staging/local compatibility uses `PII_KEK` and a distinct
`PII_KEK_NAME` as base64-encoded 32-byte secrets. Only local development may
set `ALLOW_DEV_PII_KEY=true`; recipient account references and names are then
sealed by piivault and account uniqueness uses keyed blind indexes. Set
`PII_BACKFILL=true` for a one-shot migration run that seals legacy plaintext
rows, verifies zero remain, and exits without opening service listeners. Normal
startup also fails closed while legacy plaintext fields remain, preventing
encrypted and plaintext uniqueness rules from being active at the same time.
`PII_VERIFY=true` is available as a verification-only one-shot.
Production also requires `PII_SHRED_TOKEN`, which authorizes only the internal
retention shred endpoint; local development supplies a built-in token.

```sh
DATABASE_URL=postgres://… PARTNER_ADAPTERS_ADDR=localhost:8080 COMPLIANCE_ADDR=localhost:8085 \
IDENTITY_ADDR=localhost:8090 go run .
```

Tests: `go test ./...`; the repository tests need
`RECIPIENTS_TEST_DATABASE_URL`.
