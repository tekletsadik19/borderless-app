# notifications

Turns a domain event into a push in the person's language, respecting their
preferences and quiet hours. Internal gRPC only (`NotificationsService`); the
app never calls it directly.

## What it does

- `Notify(event_id, user_id, kind, params)` — idempotent on (event, user): a
  retry sends nothing twice. Kinds: transfer completed / failed / held, new
  device sign-in, rate alert.
- Copy in en, am, om, ti (`internal/notify/templates.go`). Unknown locale falls back to English.
- Preferences: language, push on/off, quiet hours (with UTC offset). Security
  alerts ignore both; everything else is deferred past quiet hours and sent by
  a 30-second dispatcher (`FOR UPDATE SKIP LOCKED`, so replicas never double-send).
- Dead device tokens are dropped on first failure. A token that moves to another
  user leaves the first.
- Device tokens and persisted delivery parameters (such as recipient names) are
  encrypted with `piivault`; tokens use a keyed blind index, and retention
  shredding destroys the service-local keys.
- The transfers saga calls `Notify` best-effort when a transfer completes or
  fails (3 s timeout, errors swallowed, event id = transfer id + kind). A down
  notifications service never affects money.

## Providers

- `APNS_KEY_FILE` (+ `APNS_KEY_ID`, `APNS_TEAM_ID`, `APNS_TOPIC`): APNs token auth (ES256 JWT, refreshed every 40 min).
- Otherwise a simulated provider logs and delivers nothing. Set
  `NOTIFICATIONS_SIMULATION_ALLOWED=false` (prod does) to refuse to start without APNs.

## Not done / needs a human

- Apple Developer APNs key (.p8) and its mount in prod.
- Native-speaker review of the am / om / ti copy.
- Android (FCM) provider and email: not built.
- No event backbone yet, so callers invoke `Notify` synchronously.

## Privacy configuration

Production requires `PII_KMS_KEY_NAME`, `PII_REQUIRE_KMS=true`, `PII_BLIND_INDEX_KEY`, and
`PII_SHRED_TOKEN`; the production KMS key is dedicated to this service. Staging
compatibility uses `PII_KEK` and `PII_KEK_NAME`. Set `PII_BACKFILL=true` for a
one-shot migration of legacy plaintext device tokens and delivery parameters;
normal startup fails closed until `PII_VERIFY` or the normal verification path
finds none.

## Tests

`go test ./internal/...`; the Postgres test needs `NOTIFICATIONS_TEST_DATABASE_URL`
and runs as the restricted runtime role in CI.
