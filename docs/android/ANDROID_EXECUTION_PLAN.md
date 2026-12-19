# Borderless Android Execution Plan

Status: **Phase 0 complete; Phase 1 in progress**  
Last reviewed: 2026-12-14

This plan turns the Kotlin/Compose proposal into a security-gated delivery
plan. Android must remain visually aligned with iOS, while the server remains
authoritative for identity, quotes, balances, compliance, and transfers.

## Non-negotiable security boundaries

- Android Keystore/StrongBox holds a non-exportable P-256 device signing key.
  The backend registers, rotates, and revokes the public key.
- Play Integrity is a backend-verified risk signal, not device binding. High
  risk requests bind the verdict to a hash of the exact request.
- Release builds allow HTTPS only. Local development never weakens release
  network policy.
- No OTP, PIN, JWT, refresh token, private key, or provider credential is
  stored in logs, analytics, screenshots, Room, or the APK.
- Money uses integer minor units and server-issued quote/transfer identifiers;
  the client never decides balances, rates, fees, compliance, or settlement.
- Every money mutation has an idempotency key. Retries never guess the result
  of an unknown mutation.
- Sensitive local data is minimized, encrypted when required, excluded from
  backup, and deleted on logout/device removal according to retention policy.

## Toolchain and architecture

- Kotlin 2.5.x, Java 17, Android Gradle Plugin 9.x, and a pinned Compose BOM.
- Jetpack Compose + Material 3 with a custom `BorderlessTheme` driven by the
  shared design tokens.
- MVI reducers with immutable state and `StateFlow`; type-safe navigation.
- Hilt for dependency injection; Room for the minimal outbox; WorkManager for
  durable, constrained retries.
- Connect-Kotlin clients generated from `proto/`; no duplicate payment models.
- `minSdk 26`; target/compile SDK upgraded through CI after SDK validation.

## Delivery gates

### Phase 0 — Threat model and contracts (complete)

- [x] Identify account takeover, OTP abuse, replay, device loss, tampering,
      duplicate transfer, data leakage, and supply-chain threats.
- [x] Define server-authoritative money and idempotency boundaries.
- [x] Define iOS/Android visual-parity source: shared tokens, copy, states,
      and scenario tests.
- [ ] Add explicit Android request/response contracts to `proto/` where gaps
      remain; do not invent mobile-only payment semantics.

### Phase 1 — Secure shell (in progress)

- [x] Create the Android Gradle project and a launchable Compose shell.
- [x] Separate release network policy from local development.
- [x] Disable Android backup for the app shell.
- [ ] Add dependency locking, verification, lint, Detekt, secret scanning,
      and release artifact checks.
- [x] Add the Keystore device-key primitive; backend registration contract is
      still required before it can authenticate requests.
- [x] Align `identity-auth` verification with Android P-256 public keys while
      preserving iOS Ed25519 compatibility.
- [x] Add encrypted-at-rest session storage and a typed Identity client
      boundary.
- [x] Pin Connect-Kotlin code generation and add the HTTPS-only identity
      transport adapter.

### Phase 2 — Identity and session security

- [ ] OTP request/verify with server throttling and generic errors.
- [ ] Short-lived access tokens and rotating, device-bound refresh tokens.
- [ ] Biometric/PIN-gated use of the Keystore key.
- [ ] Backend verification of Play Integrity, request binding, and tiered
      enforcement.
- [ ] Logout, revocation, key rotation, lost device, and account recovery tests.

### Phase 3 — Data and money safety

- [ ] Encrypted/minimal local state and backup exclusion.
- [ ] Idempotent outbox with explicit `UNKNOWN` mutation state.
- [ ] Quote display/expiry/confirmation from server values.
- [ ] Transfer state machine where illegal client states are unrepresentable.
- [ ] Duplicate-submit, retry, offline, timeout, and reconciliation tests.

### Phase 4 — UI parity and accessibility

- [x] Add the first MVI onboarding flow shell: Welcome, phone, OTP, and
      passcode states.
- [ ] Consume the shared design tokens and match iOS onboarding states.
- [ ] Screenshot comparisons for spacing, typography, icons, loading, errors,
      and all four supported languages.
- [ ] TalkBack, contrast, touch-target, font-scaling, and reduced-motion checks.

### Phase 5 — Release assurance

- [ ] Unit, reducer, screenshot, instrumented, scenario, and security tests.
- [ ] Dependency/SBOM review and signed release artifact.
- [ ] Internal Play track, staged rollout, rollback drill, and independent
      security review before real-money enablement.

## Current execution decision

The first code slice is deliberately small: a secure, launchable app shell
with the correct module boundary and build variants. Auth and money screens are
not production-ready until their Phase 2 and Phase 3 gates pass.

## References

- [Android security best practices](https://developer.android.com/privacy-and-security/security-best-practices)
- [Android Network Security Configuration](https://developer.android.com/privacy-and-security/security-config)
- [Play Integrity standard requests](https://developer.android.com/google/play/integrity/standard)
- [Repository architecture plan](../architecture/ARCHITECTURE.md)
