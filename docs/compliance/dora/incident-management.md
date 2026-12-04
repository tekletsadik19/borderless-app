# ICT incident management and reporting

Owner: **head of engineering** (operational) with **compliance** (regulatory
reporting). Applies to every ICT-related incident and to payment-related
operational or security incidents.

## Detection

These signals are emitted by the system today. Alerting rules match on the
exact message (error level unless noted); each is a potential incident.

| Signal (log message) | Emitted by | Meaning | Severity to start from |
|---|---|---|---|
| `ledger invariant violated` (field `check`) | ledger | Unbalanced transaction, negative customer balance, stale hold or currency imbalance | **Major candidate** (customer funds) |
| `safeguarding shortfall` | reconciliation | Bank holds less than owed to customers | **Major candidate**; fix the same day |
| `safeguarding statement missing` | reconciliation | Bank statement 12h overdue | High |
| `safeguarding excess` (warn) | reconciliation | Firm money mixed with customer money | Medium |
| `reconciliation break` (field `reason`) | reconciliation | Partner statement, instruction and ledger disagree | High; `NOT_BOOKED` / `UNEXPECTED_ON_STATEMENT` → major candidate |
| `audit chain broken` | audit | Audit log tampered with or truncated | **Major candidate** (security) |
| Temporal replay failure in CI | transfers CI | A deploy would wedge in-flight transfers | Blocks the release (not an incident) |

Still to wire (open issues): service health and SLO burn-rate alerts (#52,
#54), partner outages (#85), sanctions list staleness (#68).

## Classification

DORA classifies an incident as **major** using the criteria of the RTS on
classification (Art. 18): clients and counterparts affected, reputational
impact, duration and service downtime, geographical spread, data losses
(availability, authenticity, integrity, confidentiality), criticality of the
services affected, and economic impact. **Confirm the exact thresholds in the
final RTS**; until then treat as major any incident that:

- affects customer funds (a ledger invariant, safeguarding shortfall,
  unexplained reconciliation break), or
- makes sending money unavailable for more than 2 hours, or
- involves unauthorised access to or loss of customer data, or
- is a successful malicious attack on a critical system.

Record the classification decision and who made it, with the time, in the
incident log.

## Reporting a major incident (Art. 19)

Clock per the RTS/ITS on reporting — **confirm against the final text**:

| Report | Deadline |
|---|---|
| Initial notification | Within **4 hours** of classifying it as major, and no later than **24 hours** after detection |
| Intermediate report | Within **72 hours** of the initial notification (and when the situation changes materially) |
| Final report | Within **1 month** of the latest intermediate report, once root-cause analysis is complete |

Reports go to the NCA in the ITS template. A major incident that affects
customers' financial interests also requires informing them without undue
delay (Art. 19(3)). Significant cyber threats may be notified voluntarily.

## Response steps

1. **Contain.** Stop the harm first: pause transfers on the affected rail
   (partner kill switch, #85), freeze affected accounts (back office), revoke
   credentials.
2. **Assess** with the classification above; open an incident record
   (timeline, people, systems, customers affected).
3. **Notify** internally (management body for major incidents) and start the
   reporting clock if major.
4. **Recover.** For data loss or corruption follow the
   [DR runbook](../../runbooks/disaster-recovery.md); for a compromised signing
   key the [JWT key rotation runbook](../../runbooks/jwt-signing-key-rotation.md).
   After any restore, the ledger invariant checks must pass before payouts
   resume.
5. **Communicate** (below).
6. **Close** with the post-incident review.

## Communication

- Customers: in-app status and plain-language transfer status already exist;
  for a major incident affecting funds, a direct message stating what happened,
  whether their money is safe, and what to do.
- Partners (EMI, payout aggregator): per contract notification duties.
- Never speculate about cause before the review.

## After every incident

Post-incident review within 10 working days: timeline, root cause, why
detection did or did not catch it, actions with owners and dates. Feed actions
into the backlog and, for recurring causes, into the resilience testing plan.
