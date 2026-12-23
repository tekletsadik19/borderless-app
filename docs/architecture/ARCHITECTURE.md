# Borderless — Founding Technical Architecture Plan

## Context

Borderless is a mobile-first remittance and family-finance app for the Ethiopian diaspora in Europe (EUR→ETB corridor), described in `Borderless_Investor_Briefing (2).docx`. The workspace (`/Users/apple/Desktop/borderless`) is currently empty except for that briefing — this is a greenfield build, not an existing codebase. The user wants to plan (not yet build) the technical architecture, starting mobile-first, before deciding what to scaffold first.

Confirmed direction from the user:
- **Native mobile**: iOS (Swift/SwiftUI) and Android (Kotlin/Compose) as two separate codebases, matching the briefing's "Revolut-grade" positioning — not React Native/Flutter.
- **Real backend planned in parallel**, not just a mock layer — an event-driven microservices platform, all in **Go** (diverges from the briefing's stated Kotlin+Go split — see below).
- Everything is **simulator-first**: every external partner (SEPA, cards, telebirr, M-Pesa, Kacha, Yaya, KYC vendor, Ethiopian bank) sits behind an adapter with a high-fidelity simulator, so the full 35-feature product can be built and demoed before any partner contract is signed.

**Backend language decision: Go for every service, not Kotlin+Go.** The briefing's Kotlin (business logic) + Go (edge) split was written for a 14-16 person org; at seed-stage team size (1-4 backend engineers running 20 services) one language wins on hiring/onboarding, one build system and CI pipeline, Temporal's Go SDK is the most mature/idiomatic of any language binding (Temporal itself is written in Go), and Go's lower per-service memory footprint and fast cold starts matter on a lean seed-stage GKE budget. This is investor-facing framing in the briefing, not a technical constraint — "Go-based microservices" is an equally credible fintech-scale story (Uber, Monzo's early services, Segment). Update the briefing's tech-stack language accordingly when it's next revised.

This plan is the founding architecture document intended to guide the first ~3 months of build, sized for a very small team (1–4 people), and to produce the earliest possible working, simulator-backed demo.

## Mobile Architecture

**iOS**: MVVM + unidirectional state (hand-rolled, TCA-inspired: `View` + `ViewModel` exposing `State`/`Action`, `@Observable`, iOS 17+). Money-critical flows (send, review) use explicit state machines so illegal states are unrepresentable. `NavigationStack` + per-flow `Coordinator`. Local outbox (GRDB/SQLite) for idempotent offline-safe money mutations.

**Android**: MVI (Compose + `StateFlow`), Navigation-Compose with type-safe routes, Room as local outbox + `WorkManager` for guaranteed retry. Same idempotency-key discipline as iOS.

Both platforms stay natively idiomatic — no shared cross-platform UI layer. Parity enforced at the **contract level** (shared `.proto`, shared design tokens, shared QA scenario suite), not code level.

**Mobile↔backend transport**: **Connect (gRPC-Web-compatible)** via Connect-Swift / Connect-Kotlin, generated from the same `.proto` files used for service-to-service gRPC — avoids maintaining a second (REST/OpenAPI or GraphQL) contract that drifts from the internal one. REST kept only as an escape hatch for partner webhooks.

**Auth**: short-lived JWT + rotating refresh token. Refresh sessions are bound
to a non-exportable device key (App Attest/Keychain on iOS, Android Keystore /
StrongBox on Android); App Attest and Play Integrity are server-verified
integrity and risk signals layered on top, not the device-binding primitive.
Session freeze is enforced backend-side via a revocation check on every
request, not token TTL.

**i18n (English, Amharic, Afaan Oromo, Tigrinya)**: per-language resource catalogs (iOS String Catalogs, Android `values-am/om/ti`) fed by **Lokalise** for community-translator workflows. Bundle **Noto Sans Ethiopic** on both platforms (don't assume system font coverage). No RTL needed. Design components for 20-40% text expansion (Amharic/Tigrinya) — verified via snapshot tests. Locale-aware ICU number/currency formatting (`am_ET`, `ti_ET`, `om_ET`).

**Biometrics/security**: PIN hash verified server-side; Face ID/Touch ID →
Keychain (iOS), BiometricPrompt → Keystore/StrongBox (Android). The public
device-key registration, rotation, and revocation are owned by Identity/Auth;
App Attest / Play Integrity feed server-side integrity and fraud decisions.

**Design system**: shared Figma token source exported to native SwiftUI (`BorderlessUI` package) and Compose (`BorderlessTheme` module) independently. Low-end-device-first: minimal heavy animation, skeleton loading states, CDN-served pre-resized images, conservative Android minSdk (API 26+).

**Cross-platform visual parity**: SwiftUI cannot run on Android (it's an Apple-only framework), so parity is achieved by design, not by shared framework code. Android's native Compose bottom tab bar and icon set are built to visually mirror iOS 17's chrome — SF Symbols are Apple-licensed and cannot be used on Android, so the design system ships a custom icon set styled to match rather than reusing SF Symbols assets. Both apps stay 100% native and platform-idiomatic; only the visual language is shared, via the token pipeline above.

**Chat Pay: build in-house**, not a vendor SDK (Stream/Sendbird/GetStream). Chat Pay embeds money primitives (live transfer-status cards, money requests, ledger-aware family groups) that vendor chat SDKs don't model — bolting that on defeats the point of buying, and this is named as a core moat in the briefing. Backend `chat` service owns typed message objects (`TransferCard`, `MoneyRequest`, `BillPhoto`, `VoiceNote`); `realtime-gateway` service fans out over WebSocket + push; Temporal saga events flow into chat via Kafka to update `TransferCard`s in place. Mobile just needs a WebSocket client, no SDK.

**KYC vendor**: **Sumsub** (backup: Onfido) — strong emerging-market/diaspora document coverage, mobile SDK, webhook model. Sits behind an `IdentityVerificationPort` adapter with a `SimulatedKycAdapter` default (configurable pass/fail/manual-review outcomes) so mobile capture UI never changes when the real vendor is wired in.

**Push**: FCM/APNs, decisions about copy/timing centralized in backend `notifications` service.

**Camera capture**: AVFoundation (iOS) / CameraX (Android) custom capture UI for KYC framing; liveness/fraud detection handled by the KYC vendor SDK, not built in-house.

**Third-party SDK picks**: DI — Factory (iOS) / Hilt (Android); images — Kingfisher / Coil; local DB — GRDB / Room; analytics — Amplitude (EU residency option); crash/observability — Sentry (same org spans mobile + backend); feature flags — **Unleash self-hosted** (upgrade path to LaunchDarkly), needed from day one since every feature ships behind a flag; testing — XCTest + swift-snapshot-testing / JUnit5 + Paparazzi.

**CI/CD**: fastlane + GitHub Actions (macOS runners for iOS), TestFlight/Play internal tracks for daily builds, a separate clearly-labeled "DEMO — simulated" track for investor/partner builds.

**Testing**: unit (ViewModel/reducer logic) → snapshot/UI (catches text-overflow across 4 languages) → **simulator-driven scenario tests** (drive the real app against the backend's ops control panel forcing "telebirr down," "compliance hold," etc. and assert correct UI recovery) — this last layer is the most important given the architecture and should exist before Wave 1 is considered done.

## Backend Architecture

**Repo**: single monorepo for all 20 services (separate top-level dirs for `ios/`, `android/`, `backend/`, all in one repo — see structure below). **Go workspaces** (`go.work`) across all services, one shared module structure, one linter/formatter config (`gofmt`/`golangci-lint`). Bazel rejected for now (revisit at 20+ backend engineers).

**Adapter/simulator pattern** (the single most important shared infrastructure — gates every partner integration):
- Port/adapter interfaces defined **per capability**, not per partner: `PayoutAdapter`, `PayInAdapter`, `IdentityVerificationPort`, `BillerAdapter` (Go interfaces in `backend/libs/adapters`). Normalized request/result contracts hide partner-specific payloads; only the `partner-adapters` service ever imports a partner SDK.
- `AdapterRegistry`: config-driven (Postgres + feature flag), resolves `(capability, partnerId) → implementation`. Per-partner mode (`SIMULATED | LIVE_SANDBOX | LIVE_PROD`) flippable without touching other services.
- Simulated adapters: configurable latency distributions, per-scenario failure-rate tables, async callback emulation via delayed Kafka events (so Temporal workflows behave identically simulated vs real).
- **Ops control panel** (in `back-office` service frontend): lets a non-engineer force named scenarios for specific accounts/next-N-transactions — same underlying config table as the registry. Every simulated response carries `simulated: true` propagated to audit logs and demo-build UI badges, enforcing "demo builds cannot move real money" structurally.

**Ledger** (append-only double-entry, owned solely by `ledger` service): `accounts` (owner, currency, type) + `ledger_entries` (signed integer minor-units amounts, `transaction_id` groups matched debit/credit pairs, `UNIQUE(idempotency_key, account_id)` enforced at the DB level). Corrections are new offsetting entries, never updates/deletes.

**Idempotency**: every money-mutating request carries a client- or workflow-generated key (UUIDv7). Enforced at the DB uniqueness constraint, so retries (mobile or Temporal's at-least-once activity semantics) can never double-post.

**Transfer saga (Temporal)**: one workflow execution per transfer — ReserveQuote → RunComplianceCheck (may HOLD, signal-driven resume) → InitiatePayIn (async, awaits signal) → PostLedgerEntry → InitiatePayout (async, awaits signal) → PostLedgerEntry → EmitTransferCompletedEvent, with an explicit compensation path (refund + reversal entries + failure event) on any failure after pay-in. Workflow query handlers back the mobile live transfer tracker directly. This gives "no transfer stuck halfway" structurally, not by convention.

**Reconciliation**: nightly job (`reconciliation` service) diffs ledger vs partner statements (simulated from month one), flags mismatches to back office.

**API contracts**: mobile↔backend via Connect/gRPC from shared `proto/`; service↔service via typed gRPC (sync) + **Kafka with a shared transactional-outbox library** (`backend/libs/outbox`, used identically by every publishing service) for events; partner webhooks via REST, translated to internal events immediately at the `partner-adapters` boundary.

**Local dev**: **Tilt + kind** (Kubernetes-in-Docker), not docker-compose — matches the real GKE/Linkerd-mTLS target environment so nothing drifts between laptop and cluster. Redpanda (Kafka-API-compatible, lighter) locally, Temporal dev-server mode. `tilt up` should bring up the full simulated platform.

**Workflow orchestration**: **Temporal Cloud** recommended over self-hosting, so a 2-person platform team doesn't operate a stateful cluster from day one. Use Temporal's **Go SDK** throughout — the most mature/idiomatic binding, consistent with the all-Go backend.

## Vendor Landscape (summary)

| Category | Choice | Sits in |
|---|---|---|
| KYC | Sumsub (backup Onfido) | Backend adapter + mobile SDK |
| EU SEPA/e-money partner | TBD BaaS/EMI (Railsr/Modulr/Treezor-class) | Backend adapter — simulated until signed |
| Card processing | PCI-DSS processor (Adyen/Stripe-class) | Backend adapter — simulated until signed |
| Ethiopian payout rails | Direct telebirr/M-Pesa/Kacha/Yaya integration | Backend adapter — simulated, flag-gated per partner |
| Chat | In-house | Backend `chat` + `realtime-gateway` |
| Push | FCM/APNs | Mobile + `notifications` service |
| Analytics | Amplitude | Mobile |
| Crash/observability | Sentry | Mobile + backend (unified org) |
| Feature flags | Unleash self-hosted | Mobile + backend |
| i18n | Lokalise | Build tooling |
| Infra | GCP (EU), GKE, Terraform, Linkerd | Backend |
| Events | Kafka (prod) / Redpanda (local) | Backend |
| Workflow | Temporal Cloud | Backend |

## Monorepo Structure

```
borderless/
├── docs/{architecture,product,compliance}/
├── proto/{identity,quotes,transfers,ledger,compliance,billpay,chat}/  + buf.yaml
├── backend/                # all services in Go, go.work workspace
│   ├── services/{api-gateway,realtime-gateway,identity-auth,quotes-fx,
│   │   transfers,ledger,compliance,billpay,chat,scheduler,notifications,
│   │   growth,reconciliation,audit,back-office,partner-adapters,
│   │   simulator,service-template}/
│   ├── libs/          # outbox, idempotency, observability wrappers, adapters (Go interfaces)
│   └── infra/{terraform,k8s,tilt}/
├── ios/
│   ├── Borderless.xcodeproj, Borderless/
│   ├── Packages/{BorderlessUI,BorderlessNetworking}/
│   └── fastlane/
├── android/
│   ├── app/, core-ui/, core-network/
│   └── fastlane/
├── web/back-office/    # ops + control panel frontend
├── tools/i18n-export/
└── .github/workflows/  # path-filtered per app/service
```

## Phased Build Sequence — First 3 Months (1–4 people)

**Month 1 — Contracts and skeletons**: core `.proto` (identity, quotes, transfers, recipients) first — highest-leverage artifact, unblocks both teams. GCP/Terraform baseline, kind+Tilt loop, a single Go service template, path-filtered CI. Ledger schema + invariant enforcement. Mobile: repo scaffolds, design tokens v1, onboarding UI against stub responses. Temporal saga skeleton (logging only, no real activities).

**Month 2 — Simulated send flow end-to-end**: `partner-adapters` + registry with simulated SEPA/telebirr/M-Pesa/Kacha/Yaya adapters. `quotes-fx` with rate-lock. Real Temporal saga against simulated adapters, full path to ledger + completion event. `compliance` stub producing HOLD states. Mobile: recipients, converter/quote, review & confirm, first live tracker. Real JWT + device binding.

**Month 3 — Demoable Wave-1 core + simulator polish**: ops control panel usable by non-engineers. `audit` + `notifications` wired. Mobile: account security, history/receipts, cancel & refund, chat-support stub. **First internal TestFlight/Play-internal demo build** covering the full simulated core send flow — the earliest defensible "working demo" milestone, meant to open partner due-diligence conversations per the briefing's stated strategy. Begin Chat Pay backend skeleton in parallel.

Mobile never blocks on backend (builds against proto stubs from week 1); backend never blocks on mobile (drives its own simulator-scenario tests).

## Critical Path Files (once implementation starts)

- `proto/` — shared contracts, create first.
- `backend/libs/outbox/` — shared transactional-outbox library, used identically by every event-publishing service.
- `backend/services/partner-adapters/` — adapter/registry/ops-control-panel pattern the whole simulator strategy depends on.
- `backend/services/transfers/` — Temporal saga; core money-movement correctness.
- `backend/services/ledger/` — append-only double-entry schema + idempotency enforcement.
- `backend/infra/tilt/Tiltfile` — local dev loop for the full simulated platform.

## Next Step (not yet decided — flag for follow-up)

This plan covers architecture only. Before writing any code, the next planning decision is **what to scaffold first**: e.g. `proto/` + service template + kind/Tilt loop, or the iOS/Android app shells, or both in parallel. Recommend starting with `proto/` since everything else depends on it.
