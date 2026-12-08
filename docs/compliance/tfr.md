# Transfer of Funds Regulation (EU 2023/1113): payer and payee information

Issue #69. Applies since 30 December 2024. This page says what the code does
and what a person must still confirm. It is not legal advice.

## What travels with a transfer

Borderless sends from the EU to a third country (Ethiopia), so the full
information in Art. 4 accompanies **every** transfer, whatever its amount.
The EUR 1,000 threshold adds to that; it does not switch information on and
off. The rules live in one place: `backend/libs/tfr`.

| | Below EUR 1,000 | EUR 1,000 or more |
|---|---|---|
| Payer name | yes | yes |
| Payer account (wallet ID; an IBAN once a bank issues one) | yes | yes |
| Payer customer ID (the "one further identifier") | yes | yes |
| Payer date of birth, country of residence | no | yes |
| Payer identity verified (KYC `VERIFIED`) | yes | yes |
| Payee name (as the payout partner has it) | yes | yes |
| Payee account | yes | yes |

An amount in a currency other than EUR is treated as at or above the
threshold: the stricter band, never the looser.

## How it works

1. **Capture.** When a user starts identity verification they declare their
   name, date of birth and country. compliance seals that with `piivault`
   under the user's own key (table `kyc_identities`). The identity used on a
   transfer is the one declared when the vendor applicant was created, since
   that is what the vendor verifies; a restart does not change it.
2. **Record at confirm.** When the transfer saga checks a payout, compliance
   builds the record (payer from KYC, payee from the saved recipient the
   partner confirmed), decides the band, validates it and stores it in
   `transfer_information`: append-only, one row per transfer, never changed.
   Retrying returns the stored row, so a renamed recipient or edited profile
   cannot alter what a transfer carries. The band, amount and IDs are in the
   clear; names, date of birth and the payee account are sealed.
3. **Refusal.** If something the band needs is missing, the check answers
   `OUTCOME_REFUSED` with a code (`TFR_PAYER_NOT_VERIFIED`,
   `TFR_PAYER_INFO_MISSING`, `TFR_PAYEE_INFO_MISSING`) and a plain-language
   reason. The saga fails the transfer before any money is taken. A refusal is
   not a hold: nothing waits for an operator, the sender fixes the cause.
4. **Pass to the partner.** The payout step fetches the record from compliance
   (`GetTravelInformation`) and sends it in `InitiatePayoutRequest.travel`. It
   is fetched inside the activity and never returned from it, so it does not
   enter Temporal's history. A payout without it is refused by the partner
   adapter (`MISSING_INFORMATION`), and so would a real partner.
5. **Partner rejects for missing information.** The saga treats it as final:
   the recipient was not paid, so the ledger settlement is reversed and the
   sender's money is released.

"A transfer cannot complete without the required data for its band" is
enforced twice: compliance will not approve it, and the payout step will not
reach the partner without the record.

## Erasure and retention

The personal data is sealed under the payer's key. Erasing the payer
(`piivault.Shred`) makes it unreadable, in tables and backups alike, and
leaves the skeleton (band, amount, IDs) for audit. After that
`GetTravelInformation` answers `FAILED_PRECONDITION` and a payout that still
needs it fails (nothing is paid). Retention is 5 years after the transaction
(Art. 26); the shred job is the one in [data-retention.md](data-retention.md).

## Needs a person (before real money moves)

- **Compliance owner: confirm the reading in `libs/tfr`:** the threshold and
  currency, that name + wallet/IBAN + customer ID satisfy Art. 4(1), that date of
  birth and country are what we add at EUR 1,000, and whether verification must
  precede every transfer (we require it for all).
- **DPO:** the 5-year retention and the crypto-shredding approach (the key, not
  the row, is erased).
- **Payer account:** `wallet:<user id>` is an interim identifier (Art. 4(3));
  replace with the safeguarding bank's IBAN when issued.
- **Real partners:** each partner's field names, length limits and character
  sets differ. The mapping goes in that partner's adapter when its contract
  exists (#87 to #90); the record has everything they ask for today.
- **Key:** `compliance-pii` (`kek`) in staging, `prod-compliance-pii-kek` in
Cloud KMS for production (`PII_KMS_KEY_NAME`); staging/local compatibility may
use Secret Manager's base64 KEK path.
- **Known limit:** the declared identity is what the vendor was given. With a
  live Sumsub account, read the verified details back from the vendor
  (`GET /resources/applicants/{id}/one`) and compare, so the record carries
  what the document says.

## Running it locally

Verify a sender first (the simulated vendor approves any last name except
`Review`, `Reject` and `Retry`), then send. A user who has not completed KYC
gets "Please finish verifying your identity before you send money." Compose
and Tilt use a development key (`ALLOW_DEV_PII_KEY`); staging uses the
Secret-Manager KEK path and production uses its dedicated Cloud KMS key.
