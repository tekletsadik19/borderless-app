# Borderless

Money home, without the worry — a mobile-first remittance and family-finance app for the Ethiopian diaspora in Europe.

This is the monorepo for the product described in `docs/product/Borderless_Investor_Briefing.docx`. See `docs/architecture/ARCHITECTURE.md` for the founding technical architecture plan (mobile stack, backend service design, simulator-first strategy, vendor choices, and the phased build sequence).

## Layout

```
proto/       shared .proto contracts (source of truth for mobile <-> backend and service <-> service APIs)
backend/     all backend services, Go, single go.work workspace (see backend/README.md)
ios/         native iOS app (Swift/SwiftUI)
android/     native Android app (Kotlin/Jetpack Compose)
web/         internal web tools (back office, ops/simulator control panel)
tools/       cross-cutting build tooling (i18n export, etc.)
docs/        architecture, product specs, compliance docs
```

## Status

Backend services (Go, `backend/services`): ledger, transfers (Temporal saga), quotes-fx, wallet, savings, recipients,
compliance (KYC, screening, limits, monitoring, TFR, privacy), identity-auth, partner-adapters (simulated partners until
contracts exist), reconciliation, audit, back-office, notifications, scheduler, billpay, growth, chat and
realtime-gateway. Edge: the GKE Gateway routes to each service's bearer-authenticated HTTP front. See
`docs/architecture/ARCHITECTURE.md` for the design and each service's README for what is and is not done.

## Prerequisites (not yet installed on this machine)

- [buf](https://buf.build) — proto linting/codegen. Installed via `go install github.com/bufbuild/buf/cmd/buf@latest` (or `brew install bufbuild/buf/buf`); make sure `$(go env GOPATH)/bin` is on your `PATH`.
- [Tilt](https://tilt.dev) + [kind](https://kind.sigs.k8s.io) — local Kubernetes dev loop (`brew install tilt-dev/tap/tilt kind`)
- Go 1.25+ (already installed)
- Xcode (for `ios/`), Android Studio (for `android/`)

## Everything is simulator-first

No backend service should ever call a real partner (SEPA, cards, telebirr, M-Pesa, 
Kacha, Yaya, KYC vendor, Ethiopian bank) directly. All partner calls go through `backend/services/partner-adapters`, which defaults every adapter to a simulated implementation until a real partner contract and sandbox credentials exist. See `docs/architecture/ARCHITECTURE.md` for the adapter/registry design.
