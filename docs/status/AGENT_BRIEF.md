# Borderless backend: brief for an AI agent taking over

Repo: tekletsadik19/borderless-app, local `/Users/apple/Desktop/borderless`. Go monorepo (`backend/go.work`), protos in `proto/`, roadmap issues #47-#99 (tracking issue #99). Fuller notes: `docs/status/HANDOFF.md` (untracked on purpose).

## Rules you must follow
- One issue = one branch = one PR, squash-merge. At most 1-2 parallel agents.
- NEVER merge with red or missing CI. Never merge an agent's PR without reading its diff.
- NEVER `git add` `docs/status/` (a safety classifier blocks it). Stage specific paths, e.g. `git add backend proto ios .github`.
- Commit trailer: `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`. PR body ends with `Generated with Claude Code`.
- Skip web (#65). Do not put personal details in external requests.

## Current blocker (do this first)
GitHub Actions does not start jobs: "recent account payments have failed or your spending limit needs to be increased". A human must fix Billing & plans. Until then nothing can merge.

## State
Merged to main: #118-#123 (observability, SLOs, back office, tier change, stuck-transfer watchdog, notifications).

Open stacked PRs, merge in this order, retargeting the next to `main` after each merge, re-running CI first:
#124 scheduler (#63) <- #125 billpay (#92) <- #126 growth (#94) <- #127 chat (#97) <- #128 realtime-gateway (#40) <- #129 mobile fronts and gateway routes <- #130 housekeeping (#55).
All were verified locally: go vet, golangci-lint, `go test -race` on Postgres as the restricted role (`BORDERLESS_TEST_AS_RUNTIME_ROLE=1`), `kubectl kustomize` for dev/staging/prod, `terraform test` in `backend/infra/terraform/envs/prod`, `buf lint`.

## Not done
- #71 STR reporting, #72 push-payment fraud controls, #75 payee verification, #76 regulatory tracker
- Rest of #74 (piivault in identity-auth and recipients), #66 operator retry/switch-rail (needs a versioned workflow signal), #54 remainder
- P1/P3: #79, #82, #83, #84, #85, #86. Live partners #87-#90 are blocked on contracts.
- realtime-gateway runs a single replica (needs shared pub/sub). iOS WebSocket client not built.
- billpay and chat use simulated adapters; prod sets `*_SIMULATION_ALLOWED=false` so they refuse to start until real ones exist. Bill pay has no compliance screening or limits yet.

## Needs a human
APNs .p8 key; native review of am/om/ti notification copy; biller contract; malware scanner; staging secret `compliance-pii` (key `kek`); Sumsub, yente, Temporal Cloud, GCP and on-call accounts; DPO and compliance-owner sign-offs; IAP/OAuth and DNS.

## Conventions and pitfalls
- Design: idempotent steps keyed by event/transfer/approval id; fail closed; append-only compliance tables (`pgaccess.Prepare` + `MutableTables` give the runtime role UPDATE only on listed tables).
- Temporal: workflow shape changes need `workflow.GetVersion`; never change activity signatures.
- Ledger transaction ids MUST be UUIDs (billpay once used a string). Make test ledger fakes enforce it.
- Internal-only protos go in `exclude_types` in `proto/buf.gen.yaml`. After editing a proto run `make proto-gen`, then `git checkout backend/gen/go/go.mod backend/gen/go/go.sum` (it dirties them). Do not run `go work sync` (it rewrites every go.mod).
- buf lint requires a distinct Request/Response message per RPC.
- Adding a service: copy `backend/services/audit` entries via a wiring script (go.work, compose, k8s base and overlays, external-secrets, terraform lists, tilt, CI env and test line, release SERVICES). Also update the prod terraform test counts in `backend/infra/terraform/envs/prod/tests/plan.tftest.hcl`. Check prod's default-deny NetworkPolicy.
- Mobile-facing services expose a bearer-authenticated front via `backend/libs/mobilefront` on port 8081, plus a route in `backend/infra/k8s/components/api-gateway/gateway.yaml`.
- macOS: `sed -i ''`. Lint with `GOTOOLCHAIN=go1.26.10 ~/go/bin/golangci-lint run ./<svc>/...` from `backend/services`.
