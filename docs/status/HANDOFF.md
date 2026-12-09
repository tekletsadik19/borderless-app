# Borderless backend: handoff (2026-12-06)

Paste this file into a fresh session as the first message, or say "read
docs/status/HANDOFF.md and continue". Repo: `/Users/apple/Desktop/borderless`,
GitHub `tekletsadik19/borderless-app`. Tracking issue: #99 (phases 5-10).

## How we work (decided with the user)

- One issue = one branch off `origin/main` = one PR. Squash-merge; **the user
  authorized merging green PRs** ("merge, continue... finish industry standard
  way"). Never merge a PR whose CI isn't fully green. Never merge an agent's PR
  without reviewing its diff first.
- Co-author trailer on commits: `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`
  (the model changed from Opus 5.5 to Sonnet 5.5). PR bodies end with
  `🤖 Generated with [Claude Code](https://claude.com/claude-code)`. Never write a bare `@name` in PR text.
- **Cost:** keep to 1-2 parallel agents (the user was hitting the 5-hour limit with 3-4). Prefer a
  fresh session over a long one. Agents are resumable with SendMessage while their worktree exists.
- Wait for CI with a background `until` loop that looks the PR number up from the branch
  (`gh pr list --head <branch>`); never hard-code the number (I once pointed a merge watcher at the wrong PR).
- `docs/status/` is untracked on purpose: never commit it. Local Postgres 14:
  `postgres://apple@localhost:5432/postgres`; create your own uniquely named DBs and drop them.
  Docker is not running. `golangci-lint` works with `GOTOOLCHAIN=go1.26.10 ~/go/bin/golangci-lint`.
  iOS snapshot tests are recorded by CI only (workflow `ios-snapshots-record`), never locally.
- Before pushing Go: `gofmt -l backend/services backend/libs` empty, `make backend-vet`, `make backend-test`,
  and lint (CI runs gofmt, goimports, revive, unparam, staticcheck).
- Proto changes: `make proto-gen`, `cd proto && buf lint && buf breaking --against '../.git#branch=main,subdir=proto'`.
  Internal-only protos go in `exclude_types` in `proto/buf.gen.yaml` (three lists).
- A new service is wired in ~12 places; copy what `reconciliation`/`audit` did (k8s base, staging overlay patch +
  PreSync migration job, prod overlay, Terraform service lists, compose, Tilt, dev DBs, backend-ci, backend-release).
  Local ports taken: compose 8080-8089; Tilt 8081-8094 and 8233.

## State of main (`88fe8f0`, CI green incl. lint)

Merged this engagement: #46 savings/wallet/transfers real services; #100 recipients service;
#101 transfers pay only saved recipients; #102 ledger invariant checks + trial balance; #103 reconciliation
(daily three-way payout); #104 audit service (hash-chained); #105 Temporal replay guard + safer retries;
#106 prod infra (Terraform/k8s prod overlay, secrets, DR); #107 safeguarding check (camt.053); #109 DORA docs;
#110 piivault library; #111 API gateway (GKE Gateway + Cloud Armor); #112 sanctions/PEP screening;
**#108 KYC/Sumsub** (with the review fixes: compose port 8089, `PARTNER_SIMULATION_ALLOWED=false` in prod,
migration `0004_kyc`); **#113 observability** (issue #52 stays open: identity-auth, compliance, partner-adapters,
recipients, back-office not wired yet).
Closed as already done: #47, #56, #4, #81 (#67 closes with #108).

## Open PRs

| PR | Branch | Status |
|---|---|---|
| (none) | | #114 merged (TFR, closes #69) |

## Work in progress, not yet a PR

- **Back office, #64**: agent `a5c749f68b0dd99ce`, worktree `.claude/worktrees/agent-a5c749f68b0dd99ce`,
  branch `feat/back-office`. Uncommitted work in the worktree, no commits beyond main yet. It was writing
  infra wiring (dev DB lists, staging overlay). Resume it with SendMessage once usage resets (2pm Vienna)
  or take over from the worktree. Scope is in the issue and in my brief: IAP-verified staff auth,
  RBAC, maker-checker (maker != checker, expiry, execute once), audit fail-closed, read actions; staff-only so
  NOT routed through the public gateway.
- `park/event-backbone` branch: outbox/inbox/event schemas, parked on purpose (broker choice reopened:
  Pub/Sub likely better than Managed Kafka pre-launch; build together with its first consumer, #61/#62).
  Issues #48-#50 stay open with comments explaining this.

## Next issues, in order

1. (done) #108, #113 merged.
2. (done) #69 TFR, #73 limits engine (#114, #115).
3. (done) #73 limits (#115), #70 monitoring (#116; event-driven part waits for #49, case actions for #64).
3. **#74 rest**: adopt `libs/piivault` in identity-auth, recipients, KYC; retention-expiry job; DSAR export.
4. **#52 rest**, then **#54** SLOs/alerting (collector + dashboards).
5. #64 back office, then #65 web console, #66 stuck-transfer recovery.
6. P1: #85 partner mode promotion, #86 webhook ingress, #87-#90 live partners (blocked on contracts), #62 notifications, #63 scheduler.
7. P2 and housekeeping #55 (README still says "no services implemented", 8+ stale branches/worktrees).

Cleanup candidates: local branches for merged PRs, worktrees `.claude/worktrees/agent-*` for finished agents
(a2a51..., ac0e5..., ad604... already removed; a4e06... can go now that #108 is merged), `~/Desktop/borderless-agents/*`
(old iOS agent worktrees, ask the user first).

## Known follow-ups / risks recorded in PRs

- Sumsub: needs sandbox account, secret `partner-adapters-sumsub`, registry row `('KYC','sumsub','LIVE_SANDBOX')`,
  gateway route for `partner-adapters:8070 /webhooks/sumsub`. Prod must have KYC set to LIVE_PROD (the guard
  refuses simulation in prod, so it fails closed until then).
- Sanctions: needs yente hosted + OpenSanctions licence; `yenteURL` in `overlays/prod/environment.yaml` is a
  `REPLACE_ME` placeholder (full `check-prod.sh` refuses it until set); #67 (merged) does NOT yet call `ScreenCustomer`:
  wire it so customers join the daily re-screen; threshold tuning on real names.
- Prod infra is code only: needs billing account, folder/org, access policy ID, authorized networks, domain, secrets.
- Temporal Cloud account/namespace (europe-west3) + API key not created.
- Gateway: DNS for `api_domain`; Gateway API enabled on the staging cluster.
- DORA/data-retention docs need compliance-owner and DPO sign-off; regulatory dates marked "confirm".
- GitGuardian incident 13309256 on old commit `901da26` is gone from main (squash merge); can be marked false positive.
- Observed but not fixed: after the iOS font change, CI re-recorded snapshots show "Br 16,2…" truncation at the largest text size in Afaan Oromo on the Welcome screen: an app layout bug worth an issue.

## Added by #69 (TFR)

- Payer identity (name, DOB, country as declared at KYC start) is sealed per user with piivault in compliance
  (`kyc_identities`); first declaration wins (the vendor applicant is created once). Live Sumsub: read verified
  details back and compare (follow-up).
- Demo note: transfers now require a verified sender (KYC VERIFIED) and a saved recipient; the app must have
  completed KYC against the backend (simulated vendor approves any last name except Review/Reject/Retry).
  Existing amount rule still holds transfers over EUR 1,000 for review.
- #74 progress: KYC identity and TFR records use piivault; still to adopt in identity-auth, recipients; the
  retention-expiry shred job and DSAR export remain.

## Added by #70, #73, #74 part 2 (2026-12-06)

- #73 limits (PR #115), #70 monitoring (#116), #74 retention-expiry + DSAR export (#117) merged; main has all three.
- #74 still open: adopt piivault in identity-auth (phone needs a blind index for login) and recipients (name/account
  need one for the unique index); both change live lookups and need data migration. Export is a service method only;
  expose via back office (#64).
- Monitoring: event-driven part waits for #49; case actions and tier changes wait for #64 (maker-checker).
- Next: #52 rest (wire observability into identity-auth, compliance, partner-adapters, recipients), #54 SLOs, #64 back office.

## Added 2026-12-07 (autonomous overnight run)

Merged to main: #118 observability wiring, #119 SLOs/alerts/runbooks, #120 back office, #121 tier-change approval,
#122 stuck-transfer watchdog, #123 notifications service (#62).

**OPEN, NOT MERGED (stacked, merge in this order): #124 scheduler (#63) <- #125 billpay (#92) <- #126 growth (#94) <- #127 chat (#97) <- #128 realtime-gateway (#40) <- #129 mobile fronts + gateway routes <- #130 housekeeping (#55).** After each merge retarget the next PR to main.
GitHub Actions stopped starting jobs: "recent account payments have failed or your spending limit needs to be
increased" (Billing & plans). No check ran on the final commits, so I did not merge (rule: never merge without green CI).
Last real CI on #124 (before a buf-lint fix): everything green except buf lint, which is fixed; verified locally:
go vet, golangci-lint, `go test -race` on Postgres as the restricted role, kustomize dev/staging/prod, terraform test, buf lint.
**To land:** fix billing, re-run checks on #124, merge it, retarget #125 to main, re-run, merge.

- Notifications (#62): saga notifies best-effort (3 s, swallowed). Needs APNs .p8 key + native review of am/om/ti copy;
  prod sets NOTIFICATIONS_SIMULATION_ALLOWED=false so it will not start until the key is mounted.
- Scheduler (#63): Postgres claim loop, exactly one transfer per plan period; rate alerts; new RECURRING_SKIPPED push.
  Not Temporal Schedules. Savings yield accrual left in savings.
- Billpay (#92): staged idempotent payment, simulated biller network only; prod BILLER_SIMULATION_ALLOWED=false so it
  refuses to start until a real adapter exists. No compliance/limits on bill pay yet; no reconciliation of biller settlements.
- Wiring script for new services: /private/tmp/claude-501/s/712051693721/scratchpad/wire.py (clones audit's entries).
- Still to do: #94 growth, #97 chat, #40 realtime-gateway, #71 STR, #72 fraud controls, #75 VoP, #76 reg tracker,
  rest of #74, #66 operator actions, #54 remainder, #55 housekeeping, P1/P3 items. Web (#65) deliberately skipped.

- Growth (#94): referral reward paid once per verified referee (4-replica Postgres test). Needs device signal, amounts from the growth owner.
- Chat (#97): money request -> transfer, approval reserved before money moves. Needs a real malware scanner + write-once bucket (prod refuses to start on the stand-in).
- Realtime-gateway (#40): single replica (needs shared pub/sub to scale); iOS WebSocket client not done.
- #129 adds `libs/mobilefront` and the gateway routes; without it the app cannot reach scheduler/billpay/growth/chat.
- api-gateway and simulator scaffolds are marked superseded (no services to build).
- Pitfall found: ledger transaction ids must be UUIDs (billpay had a string; fixed). New services' tests should use a ledger fake that enforces it.
