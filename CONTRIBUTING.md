# Contributing

Internal repository — this guide is for Borderless engineers and
contracted contributors.

## Ground rules

- **Trunk-based development.** Short-lived feature branches off `main`,
  merged via PR. No long-running branches.
- **Every PR must pass CI** (build, test, vet, lint, security scan)
  before merge — see `.github/workflows/`.
- **No direct pushes to `main`.**
- **Money-path code requires two reviewers**, not one: anything under
  `backend/services/{ledger,transfers,partner-adapters}` or
  `backend/libs/{outbox,idempotency,adapters}`.

## Backend (Go)

- New service? Copy `backend/services/service-template` — see its
  README for the checklist (structured logging, config, health check,
  graceful shutdown, idempotency, outbox). Do not start a service from
  scratch.
- Run `gofmt -l .` and `golangci-lint run ./...` before pushing
  (`backend/.golangci.yml` is the shared config).
- Every service that calls an external partner does so only through
  `backend/services/partner-adapters` — see
  `docs/architecture/ARCHITECTURE.md` "Adapter/simulator pattern". Never
  import a partner SDK from any other service.
- Money amounts are always integers in minor units. Never use a
  floating-point type for money anywhere in this repo.

## Proto changes

`proto/` is the source of truth for both mobile↔backend and
service↔service contracts. Breaking changes require updating every
consumer in the same PR (this monorepo's whole point is atomic
cross-service proto changes) and must not remove or renumber existing
fields — additive changes only, per standard protobuf compatibility
rules.

## Mobile (iOS / Android)

- Keep the two platforms conceptually parallel (see
  `docs/architecture/ARCHITECTURE.md` "Mobile Architecture") without
  sharing UI code between them.
- Snapshot tests covering all 4 languages (English, Amharic, Afaan
  Oromo, Tigrinya) are required for any new screen, to catch text
  overflow before it ships.

## Commit messages

Present tense, imperative ("Add transfer saga compensation path", not
"Added..."). Explain *why* in the body when the reason isn't obvious
from the diff.

## Security

Found a vulnerability? Do not open a public issue. Contact the
compliance/security lead directly (see `CODEOWNERS`).
