# android

**Status: Phase 1 secure shell in progress.** The execution plan is in
[`docs/android/ANDROID_EXECUTION_PLAN.md`](../docs/android/ANDROID_EXECUTION_PLAN.md).

Native Android app (Kotlin/Jetpack Compose). See
`docs/architecture/ARCHITECTURE.md` "Mobile Architecture" for the
architecture pattern (MVI + StateFlow), navigation (type-safe
Navigation-Compose), networking (Connect-Kotlin over the shared
`proto/` contracts), i18n approach (4 languages, Ge'ez script /
Noto Sans Ethiopic), biometrics/device-binding (BiometricPrompt +
Keystore/StrongBox, Play Integrity), and the full third-party SDK list
(Hilt, Coil, Room, Sentry, Amplitude, Sumsub, etc.).

## Planned layout

```
android/
  app/                # app module
  core-ui/            # design system module (BorderlessTheme)
  core-network/       # Connect-Kotlin generated clients + wrappers
  fastlane/           # supply lane for Play Console
```

## Security rule

Play Integrity is a server-verified risk signal; it is not device binding by
itself. Device binding will use a non-exportable Android Keystore/StrongBox
key registered with `identity-auth`. See the execution plan before adding
authentication or money mutations.

## Generate API clients

The Android source set consumes generated Kotlin/Java protobuf code from
`proto/gen/kotlin/` (ignored build output). From the repository root run:

```sh
./android/tools/generate-proto.sh
```

## Before starting

Requires Android Studio. Requires `proto/` to have at least the
`identity`, `quotes`, `transfers`, `recipients` contracts defined and
`buf generate` run, so the app can be scaffolded against generated
Kotlin client stubs — see `docs/architecture/ARCHITECTURE.md` "Phased
Build Sequence" Month 1. Target conservative `minSdk` (API 26+) per the
low-end-device-first constraint.
