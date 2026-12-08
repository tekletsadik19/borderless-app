# compliance

A rule-based check the transfer saga runs before releasing funds:
amount thresholds and velocity limits, producing either an approval or
a hold with a plain-language reason and ETA the sender sees. See
`docs/architecture/ARCHITECTURE.md` and
[GitHub issue #13](https://github.com/tekletsadik19/borderless-app/issues/13).

## Status

`CheckTransfer`, `ClearHold`, and `GetHoldStatus` are implemented and
tested. Since #68 this service also serves `ScreeningService`
(`proto/borderless/screening/v1`, internal only): sanctions and PEP
screening — see [below](#sanctions-and-pep-screening). Since #67 it also owns
identity verification (KYC) — see [below](#identity-verification-kyc-issue-67).

## Sanctions and PEP screening

Why: the EU Instant Payments Regulation requires PSPs offering instant
credit transfers to check their customers against EU sanctions lists at
least daily; AML rules require screening customers (including PEPs) at
onboarding and beneficiaries before paying them.
[GitHub issue #68](https://github.com/tekletsadik19/borderless-app/issues/68).

### Where it runs

| When | Who | List (yente collection) | Trigger |
| --- | --- | --- | --- |
| Onboarding | customer (name, birth date, nationality) | `default` (sanctions + PEPs) | `ScreenCustomer`, called by identity verification (#67, not wired yet) |
| Recipient saved | beneficiary (partner's name on record) | `sanctions` | `recipients` calls `ScreenBeneficiary` on every add |
| Every transfer | sender and beneficiary | — (reads cases) | `CheckTransfer` with `recipient_id` / `recipient_name` |
| First payout to a recipient saved before #68 | beneficiary | `sanctions` | `CheckTransfer` screens it once |
| Daily | every customer and beneficiary ever screened | as above | scheduler in this service |

It lives in compliance rather than a new service because its output is a
compliance decision (a case that holds transfers), `CheckTransfer` must
read it on every transfer without another network hop, and its tables
follow the same append-only discipline as holds.

### Decisions

- Scores come from the provider; `SCREENING_HIT_THRESHOLD` (default
  0.90) and `SCREENING_REVIEW_THRESHOLD` (0.70) turn the best match into
  `HIT`, `POTENTIAL_MATCH` or `CLEAR`. Tune them against real data
  before go-live (see "Not yet").
- `HIT` or `POTENTIAL_MATCH` opens a **case** (or joins the subject's
  open case of the same or higher severity). Nothing is refused
  silently:
  - a beneficiary `HIT` is refused by `recipients`
    (`FAILED_PRECONDITION recipient_not_allowed`, deliberately vague —
    telling the sender would be tipping off) and a case is still opened;
  - a beneficiary `POTENTIAL_MATCH` is saved, and every transfer to it
    is held;
  - any open (or `TRUE_MATCH`) case on the sender or beneficiary holds
    the transfer. The hold is linked to the case and `ClearHold` refuses
    it (`FAILED_PRECONDITION`) until the case is resolved
    `FALSE_POSITIVE` with `ResolveScreeningCase`.
- A reviewer's `FALSE_POSITIVE` discounts those list entities for that
  subject: the daily re-screen does not reopen a case for the same
  match unless it scores higher than when it was discounted.
- Ge'ez-script names are transliterated to Latin
  (`internal/screening/translit.go`, a deterministic table for the
  Ethiopic syllabary) and every form is screened in one query.

### Fail closed

- The provider failing (transport, timeout, non-200, malformed answer,
  a dataset whose version cannot be dated) is `UNAVAILABLE`, never clear.
  `recipients` then refuses the add; `CheckTransfer` holds a payout to
  a never-screened beneficiary.
- **List freshness**: the scheduler records the version and date yente
  reports for each dataset (`sanctions_list_versions`). If the payout
  list is older than `SANCTIONS_LIST_MAX_AGE` (default 36h), or no
  version was ever recorded, every new payout is held and
  `"sanctions lists stale"` is logged at error level (alert on it).
  Moves without a beneficiary (savings) are not gated on freshness.
- **Audit**: every screening is appended to the audit service
  (`AUDIT_ADDR`; action `compliance.screening.{clear,potential_match,hit}`,
  references only, no names). A decision is stored before it is
  audited, so a hit blocks whether or not the audit log is up; records
  that did not make it are re-appended with the same record ID by the
  scheduler (`screening_audits` tracks confirmation). A reviewer's
  `ResolveScreeningCase` is the opposite — like reconciliation's staff
  actions, nothing is decided unless its audit record is stored first.
- `"sanctions screening case opened"` is logged at error level for
  every new case.

### Daily re-screen

A ticker (`SCREENING_EVERY`, default 15m; every replica runs one, a
Postgres advisory lock lets one work) refreshes list versions, flushes
pending audit records, and re-screens in batches (`SCREENING_BATCH`,
default 100 per provider call) every subject with no `DAILY` screening
for today (UTC). A unique index makes it once per subject per day; a
tick that stops halfway leaves the rest due for the next tick.
`SCREENING_EVERY=0` disables it — and with it list freshness, so every
payout is then held.

### Providers

`SCREENING_PROVIDER`:

- `simulated` (default; local, CI, demos): `internal/screening/simulated`,
  a built-in list of obviously fictional people, always fresh. Try:
  `Ivan Testovich Sanctionov` (hit; with birth date other than
  1970-01-01 it is a potential match), `ቡላቡላ ጎሎሞ ተሴቲ` /
  `Bulabula Golomo Teseti` (hit in either script), `Pepita Examplova
  Politika` (PEP: only in `default`, i.e. customers).
- `yente`: [OpenSanctions yente](https://www.opensanctions.org/docs/yente/),
  self-hosted so customer names stay in our cluster. `YENTE_URL`,
  optional `YENTE_API_KEY` (sent as `Authorization: ApiKey …`, for the
  hosted API), `YENTE_TIMEOUT` (10s), `YENTE_ALGORITHM` (`logic-v2`).
  Collections: `SCREENING_CUSTOMER_DATASET` (`default`),
  `SCREENING_BENEFICIARY_DATASET` (`sanctions`).

```
grpcurl -plaintext -d '{"recipient_id":"r1","owner_user_id":"u1","full_name":"ቡላቡላ ጎሎሞ ተሴቲ"}' \
  localhost:8080 borderless.screening.v1.ScreeningService/ScreenBeneficiary
grpcurl -plaintext localhost:8080 borderless.screening.v1.ScreeningService/GetListStatus
```

### Data

All screening tables (migration 0003) are append-only (triggers reject
UPDATE/DELETE/TRUNCATE for every role). `screening_subjects` holds the
personal data matching needs (name as given, birth date, nationality);
a changed detail is a new row and the newest is re-screened.

### Not yet (needs a human)

- **Hosting yente and its data**: deploying yente + its index, and the
  OpenSanctions data licence (commercial use needs a licence), plus an
  ADR on self-hosting vs. the hosted API.
- **Thresholds and false-positive rate**: measure on a sample of real
  Ethiopian names (both scripts) against real lists and tune; the
  simulated list says nothing about real false-positive rates.
- **Onboarding**: identity verification (#67) must call
  `ScreenCustomer` with the verified name, birth date and nationality.
  Until then customers are not screened at onboarding nor in the daily
  run (they are not enrolled), but any case on them still holds.
- **Removed recipients** stay in the daily re-screen (recipients does
  not tell compliance about removals).
- **Re-screen on list updates**: the re-screen is daily; screening on
  every new list version (several a day) is a possible improvement.
- **Operator auth** for `ResolveScreeningCase` and `ClearHold`
  (`decided_by` is free text), and a back-office screen for cases.
- Clearing a transfer hold after its case is resolved is still a
  separate `ClearHold` call.
- Retention/erasure policy for screening personal data (GDPR vs. AML
  record keeping).

## This is not real AML/KYC

Real identity verification is a separate, later vendor integration
(Sumsub — see `docs/architecture/ARCHITECTURE.md` "KYC vendor" and
`backend/libs/adapters.IdentityVerificationPort`). This service only
ever applies two simple, hardcoded rules:

- **Amount threshold** (`AmountThresholdMinorUnits`, 1,000.00 in a
  2-decimal currency): a single transfer above this is held,
  regardless of history.
- **Velocity** (`VelocityMaxCount` transfers or
  `VelocityMaxTotalMinorUnits` cumulative amount within
  `VelocityWindow`, 24h): too much recent activity holds a transfer
  even if it's individually small.

Both are Go constants in `internal/compliance/compliance.go`, not
configurable at runtime yet — a real rules engine (configurable
thresholds, more rule types, real risk scoring) is later work once
this stub has proven the plumbing (the transfer saga pausing on a
hold, the sender seeing a plain-language status, an operator clearing
it) actually works end to end.

## Layout

```
internal/compliance/   domain logic, no DB dependency:
  evaluate()              pure rule evaluation (amount threshold, then
                        velocity count, then velocity total — first
                        rule that trips wins, each with its own
                        plain-language reason)
  Service                 CheckTransfer records every check (approved
                        or held, for future velocity math) and creates
                        a Hold row when held; ClearHold atomically
                        moves a hold from HELD to APPROVED.
internal/postgres/
  migrations/*.sql        transfer_checks (every check, the audit
                        trail + velocity source), holds, and
                        hold_decisions (the one decision that released
                        a hold). All three are append-only: the
                        database rejects UPDATE and DELETE.
  store.go                 compliance.Store implementation. ClearHold
                        inserts the hold's decision row; its primary
                        key (hold_id) means a hold can't be cleared
                        twice, and the hold row itself never changes.
internal/server/         gRPC surface over internal/compliance.Service
                        (server.go) and internal/screening.Service
                        (screening.go)
internal/screening/      sanctions/PEP screening: decision logic,
                        Ge'ez transliteration, case rules, scheduler
  simulated/              the fictional test list
  yente/                  the OpenSanctions yente adapter
internal/clients/        audit service client
```

## Identity verification (KYC, issue #67)

This service owns each user's verification state: it is a compliance
decision about a user, it is what transfer and limit checks will read
(`GetKycStatus`), and this service already keeps append-only audit
records. identity-auth is about credentials and sessions, not about who
the person is. The vendor (Sumsub, or its simulator) is reached only
through partner-adapters.

States (`internal/kyc`): `NOT_STARTED -> PENDING -> VERIFIED |
RETRY_REQUIRED | REJECTED | MANUAL_REVIEW`. A user may restart from
`RETRY_REQUIRED` and `VERIFIED` (re-verification after a profile change),
and resume while `PENDING`. `REJECTED` is final (the schema refuses to
leave it). Vendor reviews map: GREEN -> `VERIFIED`, RED/RETRY ->
`RETRY_REQUIRED`, RED/FINAL -> `REJECTED`, on hold -> `MANUAL_REVIEW`.

- **App** (`kyc.v1.KycService`, Connect front on `HTTP_PORT` when
  `IDENTITY_ADDR` is set, bearer-authenticated, up to 11 MiB per request):
  `StartVerification` (creates the vendor applicant once, returns a session
  ID and the vendor SDK token), `UploadDocument` (document front, selfie),
  `SubmitVerification`, `GetVerificationStatus`. A `PENDING` or
  `MANUAL_REVIEW` state older than 30 s is re-checked with the vendor on
  read, so a lost webhook cannot strand a user.
- **Webhooks** arrive via partner-adapters, which verifies them and calls
  `RecordKycReview` (internal) with the review it fetched from the vendor.
  Each event key is recorded once per user, and a review that does not
  move the state records nothing, so duplicates are harmless.
- **Storage** (migration 0004, all append-only): `kyc_applicants`,
  `kyc_sessions` (document type and country per attempt), and
  `kyc_transitions`, the history: `(user_id, seq)` is the primary key, so
  concurrent writers race and the loser retries, and a trigger requires
  every row to start where the previous one ended. No images are stored
  here. The name, date of birth and country the user declared are kept
  sealed per user (`kyc_identities`, migration 0005, `libs/piivault`)
  because the Transfer of Funds Regulation needs them.

## Transfer of Funds Regulation (issue #69)

Every payout carries the payer's and payee's information. When the saga
checks a payout, `internal/travel` records it (`transfer_information`,
append-only, personal data sealed under the payer's key), refuses the
transfer (`OUTCOME_REFUSED`, nothing held) when what the band needs is
missing, and serves it to the payout step through `GetTravelInformation`.
The rules are in `libs/tfr`. See
[docs/compliance/tfr.md](../../../docs/compliance/tfr.md). Production uses the
dedicated Cloud KMS key in `PII_KMS_KEY_NAME`; staging/local compatibility uses
`PII_KEK` (`ALLOW_DEV_PII_KEY=true` for local development only).

## Operator access to ClearHold

`ClearHold` takes a free-text `cleared_by` identifier with no real
operator authentication or authorization yet — anyone who can reach
this gRPC service can clear any hold. Fine for a Phase 2 stub nothing
depends on for real money movement yet; needs real operator auth
before this is exposed beyond internal tooling. The ops control panel
(issue #10) is the intended caller once it exists.

## Running the tests

Unit tests (no database needed):

```
go test ./internal/compliance/...
```

Integration tests need a real Postgres:

```
docker run -d --name comp-pg-dev -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=compliance -p 5437:5432 postgres:16-alpine

COMPLIANCE_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5437/compliance?sslmode=disable" \
  go test ./...

docker rm -f comp-pg-dev
```

## Running the service locally

```
export DATABASE_URL="postgres://postgres:postgres@localhost:5437/compliance?sslmode=disable"
go run .
grpcurl -plaintext -d '{"transfer_id": "t1", "user_id": "user1", "amount": {"currency_code": "EUR", "minor_units": 150000}}' \
  localhost:8080 borderless.compliance.v1.ComplianceService/CheckTransfer
```

## Known accepted vulnerability

Same as the other Go-gRPC services in this repo — `govulncheck` flags
`GO-2026-6443` (grpc-go server panic) with no stable fix released yet.
See `backend/services/transfers/README.md` for the full note.

## Limits (issue #73)

`internal/limits` refuses a transfer that is over what the sender's account
tier allows, or what the payout partner accepts, before screening and before
any money moves. The sender gets a code (`LIMIT_PER_TRANSFER`, `LIMIT_DAILY`,
`LIMIT_MONTHLY`, `LIMIT_PARTNER`, `LIMIT_CURRENCY`) and a plain-language reason
that says what they can still send. A refusal records nothing and holds
nothing, so it does not count toward later limits.

- **Tiers:** `STANDARD` (every verified sender) and `ENHANCED`. A tier is the
  latest row of the append-only `account_tier_changes`; the staff-only `SetAccountTier` RPC
  writes one, idempotent on the request ID. The back office calls it after a
  maker-checker approval (`LIMIT_TIER_CHANGE`).
- **Windows:** rolling 24 hours and 30 days, counting approved and held
  transfers once each (a retried check does not count twice, and the transfer
  being checked is excluded).
- **Figures:** `limits.DefaultPolicy` (EUR). Replace the whole table with the
  `LIMITS_POLICY` environment variable (JSON, see `limits.Policy`). An invalid
  policy stops the service; a missing cap means "none allowed", never
  "unlimited".
- **Fail closed:** if the tier or the spend cannot be read, the check errors
  and the transfer does not go ahead. A currency without a policy is refused.
- **Still to do:** the partner cap is per transfer and a placeholder
  (`telebirr` 1,500 EUR). Verify the real wallet caps against NBE Directive
  NPS/10/2025 and the partner contract, and add per-recipient daily caps when
  the payout side reports balances. The existing review hold above EUR 1,000
  per transfer and the velocity rules still apply on top.

## Transaction monitoring (issue #70)

`internal/monitoring` runs versioned rules inside every payout check, after
limits and screening. A hit that asks for review (or a customer risk score of
60 or more) holds the transfer with the neutral review message (never "flagged":
that would be tipping off) and opens a **case** holding the rules that fired,
their version and evidence, the score, and a 24-hour SLA.

| Rule (v1) | Fires when | Weight | Holds |
|---|---|---|---|
| `STRUCTURING` | 3+ transfers of EUR 700-1,000 in 72 hours | 40 | yes |
| `RECIPIENT_SPREAD` | 4+ distinct recipients in 24 hours | 30 | yes |
| `MULE_FAN_IN` | 4+ distinct senders to one recipient in 7 days | 50 | yes |
| `NEW_PAYEE_HIGH_AMOUNT` | first payment to a recipient, EUR 750+ | 20 | no, scored |
| `CORRIDOR_RISK` | partner is MEDIUM (10) or HIGH (30) risk | 10/30 | no, scored |

The score is the weights plus 15 per case opened on the sender in the last 90
days (max 45). Change a rule by raising its version, never by editing one that
has decided transfers; the case keeps the version it fired at.

- **Cases** are append-only (`aml_cases`, `aml_case_events`): opened, assigned,
  notes, closed with a disposition (`FALSE_POSITIVE`, `ESCALATED`,
  `REPORT_FILED`, `CUSTOMER_EXITED`) and a note; a case closes once. The engine
  has `Assign`, `AddNote`, `Close`; the back office (#64) will call them, and
  clearing the matching hold stays a separate maker-checker action.
- **Backtest:** `monitoring.Backtest` replays scenarios on fresh state and
  reports mismatches. `Typologies()` has one scenario per rule plus ordinary
  traffic that must stay quiet; run it (it is a test) before shipping any rule
  change, and add recorded traffic as scenarios.
- **Fail closed:** if the rules cannot read their facts, the check errors.
- **Not yet:** the issue's event-driven engine needs the event backbone (#49,
  parked), so rules run synchronously in the check. A "new device" signal needs
  the app to report devices; a new recipient stands in. Corridor risk classes
  are empty (all LOW) until compliance sets them. Case SLA breaches need the
  scheduler (#63) to alert.

## Retention, erasure and access requests (issue #74)

`internal/privacy`: `RequestErasure` records the request (append-only) and
closes the account; an hourly job (`compliance:erasure` advisory lock) calls
`piivault.Shred` locally and fans out to identity-auth, recipients, and
notifications through
the internal `privacy.v1.PrivacyService` contract once the retention period
has passed (`RetentionYears`, 5, after the last recorded activity). A failed
fan-out leaves the completion unmarked and retries safely. `Export` is the
data-subject access copy. See `docs/compliance/data-retention.md` for what is
withheld and what is still open.

Production requires `PII_KMS_KEY_NAME` with `PII_REQUIRE_KMS=true`, plus
`IDENTITY_PII_SHRED_TOKEN` and
`RECIPIENTS_PII_SHRED_TOKEN` and `NOTIFICATIONS_PII_SHRED_TOKEN`; these
target-specific tokens are stored with the compliance PII secrets and sent as
gRPC metadata, never as request fields.
