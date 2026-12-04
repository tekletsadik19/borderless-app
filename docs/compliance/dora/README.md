# DORA: ICT risk management framework

Borderless is a payment (or e-money) institution in the EU, so the Digital
Operational Resilience Act (Regulation (EU) 2022/2554, applying since
17 January 2025) applies. This folder is the framework's working copy. Each
document names an owner, and every control points at the code, runbook or
alert that implements it.

> Status: drafted by engineering from the regulation and the code as it
> stands. A compliance owner must review, adopt and sign it off (DORA puts
> final responsibility on the management body, Art. 5). Where the text says
> **confirm**, check it against the final RTS/ITS text and with the national
> competent authority (NCA).

| Document | DORA articles | What it covers |
|---|---|---|
| [ICT third-party register](third-party-register.md) | Art. 28(3), ITS on the register of information | Every ICT provider, what it supports, criticality, exit plan |
| [Incident management and reporting](incident-management.md) | Art. 17–19, RTS/ITS on incident classification and reporting | Detection, classification, the major-incident clock, templates |
| [Resilience testing plan](resilience-testing.md) | Art. 24–25 | What is tested, how often, by whom, evidence |

## Proportionality

A small payment institution may qualify for the **simplified ICT risk
management framework** (Art. 16) instead of Art. 6–15. Whether Borderless
qualifies depends on its licence type and size: **confirm with the NCA**
before relying on it. This framework is written to the full standard so
nothing has to be added later.

## ICT risk management (Art. 6–15) — where each element lives

| Requirement | Implemented by |
|---|---|
| Governance and ownership of ICT risk (Art. 5–6) | Owner per document in this folder; annual review by the management body |
| Asset and dependency inventory (Art. 8) | Terraform (`backend/infra/terraform`), k8s manifests (`backend/infra/k8s`), service list in `backend/go.work`, this folder's register |
| Protection and prevention (Art. 9) | Private GKE, VPC Service Controls, CMEK, Workload Identity, least-privilege DB roles (`libs/pgaccess`), append-only ledger, secret scanning (`gitleaks`, GitGuardian) — see `backend/infra/terraform/README.md` |
| Detection (Art. 10) | Invariant checks and alerts listed in [incident management](incident-management.md#detection) |
| Response and recovery (Art. 11–12) | [Incident management](incident-management.md), [disaster recovery runbook](../../runbooks/disaster-recovery.md), [JWT key rotation](../../runbooks/jwt-signing-key-rotation.md) |
| Backup and restoration (Art. 12) | Cloud SQL PITR + cross-region backups, quarterly restore drill — [DR runbook](../../runbooks/disaster-recovery.md) |
| Learning and evolving (Art. 13) | Post-incident review template in [incident management](incident-management.md#after-every-incident) |
| Communication (Art. 14) | Customer and partner communication steps in [incident management](incident-management.md#communication) |
