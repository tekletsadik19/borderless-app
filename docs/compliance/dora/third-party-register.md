# Register of ICT third-party service providers

DORA Art. 28(3) requires a register of **all** contractual arrangements for
ICT services, reported to the NCA in the format of the ITS on the register of
information. This is the working register; export it to the official
template for submission. Owner: **compliance** (maintained with engineering).
Review: every new contract or change, and at least yearly.

"Supports a critical or important function" (CIF) means its failure would
materially impair payments, customer funds or regulatory compliance.

| # | Provider | Service | Supports | CIF | Data / location | Status | Exit / substitution |
|---|---|---|---|---|---|---|---|
| 1 | Google Cloud EMEA Ltd | GKE, Cloud SQL, Cloud KMS, Secret Manager, Cloud Storage, Cloud Armor, IAP | All production services and data | **Yes** | All customer data; EU only (europe-west3, DR europe-west1) | Contract needed | Terraform + Kubernetes are portable; data export via Cloud SQL exports; tested restore (DR runbook) |
| 2 | Temporal Technologies | Temporal Cloud (workflow engine for transfers) | Transfer execution | **Yes** | Workflow state incl. transfer IDs and amounts; GCP europe-west3 | Planned | Self-hosted Temporal on GKE (same SDK); in-flight workflows drain before cutover |
| 3 | Sumsub | Identity verification (KYC) | Onboarding, AML | **Yes** | Identity documents, biometrics; region per contract — **confirm EU** | Planned (#67) | Onfido (adapter port `IdentityVerificationPort`) |
| 4 | OpenSanctions (data) / self-hosted yente | Sanctions and PEP lists, screening engine | AML screening | **Yes** | Names screened stay in our cluster if self-hosted | Planned (#68) | Commercial list provider behind the same screening port |
| 5 | EMI / BaaS partner (TBD) | SEPA Instant pay-in, virtual IBANs, safeguarding account | Customer funds | **Yes** | Payer data, IBANs; EU | Not selected (#87) | Second EMI; safeguarding statements are camt.053 (bank-agnostic) |
| 6 | Payout aggregator (e.g. Thunes) / NBE-licensed MTO | Payouts to telebirr, M-Pesa, Ethiopian banks | Payouts | **Yes** | Payee name, account; transfer data leaves the EU (Ethiopia) — transfer impact assessment needed | Not selected (#88) | Direct rails or a second aggregator behind `PayoutAdapter` |
| 7 | FX rate provider (TBD) | Exchange rates | Quotes | Yes | No personal data | Not selected (#89) | Second provider + stale-rate circuit breaker |
| 8 | GitHub (Microsoft) | Source code, CI/CD (Actions) | Change management | No (no runtime dependency) | Source code, no customer data | Active | Any Git host; CI is plain YAML |
| 9 | GitGuardian | Secret scanning on PRs | Security | No | Source code | Active | gitleaks (already in CI) |
| 10 | Apple | App Store distribution, APNs | Customer access, notifications | Yes | Device tokens | Active / planned (#62) | None for iOS distribution; notifications degrade to in-app |
| 11 | Sentry (planned) | Error monitoring | Detection | No | Stack traces — PII scrubbing required | Planned (#52) | Cloud Logging / Error Reporting |
| 12 | SMS provider (TBD) | OTP delivery | Sign-in | **Yes** | Phone numbers | Not selected | Second SMS provider |

For each CIF provider the contract must include the Art. 30 clauses: service
description and locations, data protection, availability and incident
notification duties, audit and access rights for us and the NCA, exit and
transition support, termination rights.
