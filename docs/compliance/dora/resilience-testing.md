# Digital operational resilience testing plan

Owner: **head of engineering**. DORA Art. 24–25 require a risk-based testing
programme, at least yearly for systems supporting critical or important
functions. Threat-led penetration testing (TLPT, Art. 26) applies only to
entities designated by the NCA; Borderless is not expected to be at launch —
**confirm**.

| Test | Scope | Frequency | Evidence | Issue |
|---|---|---|---|---|
| Restore drill (PITR clone, ledger checks pass) | Each Cloud SQL database, ledger first | Quarterly | Drill report (template in DR runbook) | #80 |
| Signing-key rotation drill | identity-auth JWT key | Twice a year | Runbook checklist | #78 |
| Workflow replay | Every deploy of transfers | Every CI run | `TestReplay_EveryRecordedHistoryStillReplays` | #53 |
| Ledger, reconciliation, safeguarding invariants | Continuously in production | Every 15 min / hourly | Logs, alerts | #57, #59, #60 |
| Partner failure scenarios (down, declined, delayed, statement mismatches) | Simulator scenarios against staging | Before each release touching money movement | CI / staging test report | #83 |
| Load test of the money path | Staging | Before launch, then twice a year | Report with breaking points | #83 |
| Vulnerability scanning | Dependencies (`govulncheck`), code (`gosec`), secrets (`gitleaks`) | Every CI run | CI | — |
| External penetration test | API gateway, apps, back office | Before launch, then yearly | Pentest report and fix tracking | #82 |
| Tabletop incident exercise | Major-incident process incl. the reporting clock | Yearly | Exercise notes | #81 |

Findings are triaged within 5 working days; critical findings block a launch
or release until fixed or formally accepted by the management body.
