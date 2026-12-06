# audit

The tamper-evident record of every privileged (staff) action and every
money action: who did what, to what, when, why, and with what outcome.
See [GitHub issue #61](https://github.com/tekletsadik19/borderless-app/issues/61).

Internal gRPC only (`proto/borderless/audit/v1/audit.proto`): never
generated for or exposed to the apps.

| RPC | Who calls it |
|---|---|
| `Append` | producers: other backend services, directly over gRPC |
| `Query` | the back office: filter by actor, target, action and `occurred_at` window, newest first, cursor-paginated |
| `VerifyChain` | the back office or an operator: recompute the chain over a range and report the first broken link |

## Records

`record_id` (a client-generated UUIDv7), `occurred_at`, `actor_type`
(`user` / `staff` / `system` / `service`) and `actor_id`, `action` (a
stable dotted code such as `transfer.refund.approved`), `target_type` and
`target_id`, `reason`, `request_id`, `trace_id`, `simulated`, `outcome`
(`succeeded` / `failed` / `denied`) and a small `details` map.

**References, never personal data.** A person is identified by their ID,
not their name, phone, e-mail or account number. `details` keys must be
lower_snake_case, and a key containing a word that names personal data
(`name`, `phone`, `msisdn`, `email`, `iban`, `address`, `dob`, `passport`,
`account_number`, `card_number`, `national_id`, ...) is rejected with
`INVALID_ARGUMENT`. Values are limited to 512 characters and a record to
32 details. The check is a backstop for honest mistakes, not a filter for
arbitrary text: `reason` is free text written by the actor and producers
are responsible for what they put in it.

## Tamper evidence

Records form one hash chain. Each stores `prev_hash` (the previous
record's hash; 32 zero bytes for the first) and
`hash = SHA-256(canonical(record) || prev_hash)`, where the canonical
encoding is every field in a fixed order, each length-prefixed, with
details sorted by key (`internal/audit`, pinned by a golden-vector test).
Editing any field of a stored record, or deleting or inserting one, breaks
the chain at that point:

| `first_broken.reason` at position N | meaning |
|---|---|
| `hash` | record N's content was changed |
| `prev_hash` | record N's link was changed, or record N-1 was changed and its hash recomputed to hide it |
| `gap` | record N is missing |

Defences in depth around the chain:

- **Write-once table.** Triggers reject `UPDATE`, `DELETE` and `TRUNCATE`
  for every role, including the owner. The runtime login can only
  `SELECT`/`INSERT` (`MutableTables` is empty: the chain head is read from
  the table under a lock, not kept in a row that would need `UPDATE`).
  Unique `prev_hash` makes a fork impossible.
- **Periodic verification** (`internal/checks`). Every `AUDIT_VERIFY_EVERY`
  (default `1h`, `0` disables), one replica (advisory lock) recomputes the
  whole chain. A break is logged at error level as `"audit chain broken"`
  with the position, record ID and reason; that message is what alerting
  matches on until metrics land (#52). Each run also logs
  `"audit chain verified"` with the head position and hash.
- **Head tracking.** The chain alone cannot show its newest records being
  cut off. The checker remembers the head it verified and reports
  `head_rewritten` if that record later vanishes or changes.
- **Anchoring.** Once a day the checker logs `"audit chain anchor"` with
  the previous UTC day's closing head (position and hash). Log storage is
  outside the database's reach, so an anchor proves which chain existed
  on that day.

## Appending: ordering and idempotency

Appends serialize on one chain: each runs in a transaction that takes a
transaction-scoped advisory lock (`audit:chain`), reads the head, links
and inserts the next record (`seq` = head + 1, gapless), and commits,
which releases the lock. Throughput is one append at a time per database,
which is ample for privileged and money actions; partitioned chains are
the way out if it ever is not.

`Append` is idempotent on `record_id`: a retry with the same ID and the
same content returns the stored record (`created = false`) and adds no
link, also when retries race each other. The same ID with different
content is `ALREADY_EXISTS`. Producers generate the ID once per action
and reuse it on every retry.

The append path is the `audit.Appender` interface, so a domain-event
consumer (outbox → Kafka, #48–#50) can feed the same path later, using the
event ID as the record ID.

## Producers

- `reconciliation` `ResolveException` →
  `reconciliation.exception.resolved` (actor: the staff identity, target:
  the `reconciliation_item`). **Fail-closed**: the resolution is written in
  a transaction that commits only after its audit record is stored; if the
  audit service is unreachable (after retries with the same record ID)
  nothing is resolved and the caller gets `UNAVAILABLE`. A staff action
  that cannot be audited does not happen. In the rare case the audit
  record is stored but the resolution then fails to commit, a second
  record with outcome `failed` says so.
- `back-office` — every staff action, `backoffice.<object>.<verb>` (actor:
  the staff e-mail). Writes and maker-checker decisions fail closed the same
  way; reads of customer data are recorded after the read, and a lost read
  record is logged at error level. See backend/services/back-office/README.md.

## Running

```sh
grpcurl -plaintext localhost:8088 list                 # docker compose
grpcurl -plaintext localhost:8094 list                 # Tilt
grpcurl -plaintext -d '{}' localhost:8088 borderless.audit.v1.AuditService/VerifyChain
grpcurl -plaintext -d '{"target_type":"reconciliation_item","target_id":"<item id>"}' \
  localhost:8088 borderless.audit.v1.AuditService/Query
```

Integration tests create (and drop) their own databases on the Postgres
at `AUDIT_TEST_DATABASE_URL`, a login that may create databases, and skip
when it is unset.

## Not yet

- Anchors go to the service log only; the follow-up is writing each day's
  anchor to the write-once (retention-locked) bucket alongside the KYC
  documents, so it outlives log retention.
- Verification re-reads the whole chain every run; once the table is
  large, verify incrementally from the last verified head and run a full
  pass daily.
- No caller authentication on the internal API yet (shared with the other
  internal services; service identity / network policy is a platform
  follow-up).
- Other producers (transfers, wallet, compliance, back office) and the
  domain-event consumer.
