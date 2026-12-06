# Personal data: classes, retention and erasure

Owner: **compliance** (DPO sign-off required). Engineering implements it with
`backend/libs/piivault` (#74).

## How erasure works

Personal fields are encrypted per data subject (`piivault.Seal`). Erasure
destroys the subject's key (`piivault.Shred`): every copy of that data — in
tables, exports and backups — becomes unreadable at once, while append-only
ledger, audit and reconciliation records keep their structure and amounts.
This is crypto-shredding; whether it satisfies Art. 17 for a given record is
a legal determination: **DPO to confirm**.

Backups still contain the wrapped key until they expire, so backup and PITR
retention must stay within the erasure SLA (currently 35 days for Cloud SQL
backups; see the DR runbook).

## Classes and retention (proposed — confirm per jurisdiction)

| Class | Examples | Where | Retention | Basis |
|---|---|---|---|---|
| Identity (KYC) | Name, date of birth, ID document, selfie | identity-auth / KYC vendor | 5 years after the business relationship ends | AML record keeping (AMLR from 10 Jul 2027; national law until then) — **confirm** |
| Transaction records | Payer/payee data carried with each transfer (TFR) | transfers, ledger, audit | 5 years after the transaction | AML / Transfer of Funds Regulation — **confirm** |
| Beneficiaries | Saved recipient name, wallet number, bank account | recipients | While the customer keeps them; data used in a transfer follows that transfer's retention | Contract; AML for used ones |
| Sanctions screening | Name screened (any script), date of birth, nationality, list matches and scores, review cases and decisions | compliance (append-only), audit (references only) | 5 years after the business relationship ends, as identity — **confirm** | AML record keeping; EU Instant Payments Regulation (daily sanctions checks) |
| Contact | Phone number, email, device tokens | identity-auth, notifications | Until account closure + 90 days (fraud handling) | Contract, legitimate interest |
| Support | Problem reports, chat with support | support | 2 years | Legitimate interest |
| Technical logs | Request logs, traces (no personal data by design) | Cloud Logging | 30 days (security logs 1 year) | Legitimate interest |

After retention ends, the subject's key is shredded by a scheduled job. This
is built for what compliance holds (declared identity, TFR payer and payee
records): `internal/privacy` records an erasure request, which also closes the
account (it can no longer send money, refusal `ACCOUNT_CLOSED`), and an hourly
job destroys the key once 5 years have passed since the person's last recorded
activity. A request with no activity is due at once. Requests and completions
are append-only. Identity-auth (phone, device) and recipients (names, wallet
numbers) do not use the vault yet; see "Still open".

## Data subject requests

`privacy.Service.Export` returns what compliance holds about a person: declared
identity, verification history, and the payer and payee details recorded for each
transfer, read through the vault. For an erased person it says so and marks each
transfer's personal part unreadable. Screening results and monitoring cases are
withheld on purpose (telling a person what they were screened or flagged for is
tipping off, and access rights do not cover it): the export lists them as
withheld. Erasure requests inside an AML retention period are restricted rather
than erased until the period ends, then shredded.

The export is a service method for now: back-office tooling (#64) exposes it to
the person handling the request, and an identity check on the requester comes
with it.

## Still open (#74)

- Adopt the vault in identity-auth (phone number needs a blind index for login
  lookup) and recipients (name and account need one for the unique index). Both
  change live lookups and need a data migration, so they are their own change.
- Each other service's data class needs its own erasure request path (notifications device tokens, support).
- DPO to confirm the retention figures and that key destruction satisfies Art. 17.
