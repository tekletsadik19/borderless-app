# Android UI handoff (2026-12-19)

Start here in a new chat. It records what the Android Compose app is, how it was built, how to run it, and what is left.

## Goal

The Android app looked "a million miles away" from iOS (stock Material3, no tokens, system keyboard for the PIN). The goal is iOS-level polish on the same design system, the way Revolut does it: one set of tokens, custom components, motion and haptics, and no stock Material components.

## State: nothing is committed

All work is uncommitted on `main`. The tree also holds earlier uncommitted edits that are not part of this work:

- backend `identity-auth` files
- `android/README.md`
- `docs/architecture/ARCHITECTURE.md`
- `ios/Borderless/App/BorderlessApp.swift`
- `ios/BorderlessUITests/LiveAuthUITests.swift`
- `proto/buf.gen.yaml`

Do not stage those. Plan: branch off `main`, then make two commits:

1. **Shared tooling:** `tools/tokens/generate.py`, `tools/icons/generate.py`, `tools/flags/`, `design/icons/icons.json`, `design/icons/phosphor/**`, `design/flags/`, and the new iOS icon imagesets with `PhosphorIcons.generated.swift`.
2. **Android UI:** everything under `android/app/` plus `docs/android/`.

Commit trailer: `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`.

GitHub Actions has been blocked by a billing issue since 2026-12-07, so none of this has been through CI. The PR stack #124-#130 is held for the same reason.

## Design system pipeline (single source of truth)

| Source | Generator | Output |
|---|---|---|
| `design/tokens.json` | `tools/tokens/generate.py` | `Tokens.generated.swift` (iOS) and `android/.../design/Tokens.generated.kt` |
| `design/icons/icons.json` (Phosphor) | `tools/icons/generate.py` | iOS asset catalog and Swift enum; Android `ph_<name>_<weight>.xml` drawables and `PhIcons.generated.kt` |
| `design/flags/*.svg` (circle-flags, MIT) | `tools/flags/generate.py` | `android/app/src/main/res/drawable-nodpi/flag_<cc>.png` (192px) |

- Never hand-edit generated files.
- `--check` on the token and icon generators is what CI runs. Both pass.
- To add an icon, edit `icons.json`, then run `python3 tools/icons/generate.py --fetch` and `python3 tools/icons/generate.py`.
- To add a flag, add the region code to `REGIONS` in `tools/flags/generate.py`, run it with `--fetch`, then run it again to render. Needs `rsvg-convert` (Homebrew).
- The EU flag comes from `european_union.svg`, because `eu.svg` upstream is only a redirect stub.

## Android layout (`android/app/src/main/java/com/borderless/android/`)

- `design/`
  - `BorderlessTheme.kt`: `BTheme.colors` and `bType(token, weight)`.
  - `Components.kt`: the component kit.
    - Buttons and navigation: `PrimaryButton`, `BackBar`, `ScreenScaffold`.
    - Inputs and indicators: `OtpBoxes`, `PinDots`, `NumberPad` (supports a decimal key), `FlagIcon`, `Ph`, `pressable`.
    - Display: `InitialsAvatar`, `StatusPill`, `SurfaceCard`.
  - Generated: `Tokens.generated.kt`, `PhIcons.generated.kt`.
- `onboarding/`: Welcome, Phone (country chip and sheet), OTP (auto-submit, resend countdown), Passcode (custom keypad). It uses an MVI reducer (`OnboardingMvi`).
- `home/`: `HomeScreen`, `HomeModels` (`Money`, `HomeRepository`, `PreviewHomeRepository`).
- `send/`:
  - `SendModels.kt`: domain types, the `SendRepository` interface, `PreviewSendRepository`.
  - `SendMvi.kt`: pure `reduce(state, action)` plus `SendMvi`, which runs the effects.
  - `SendScreen.kt`: Amount, Recipients, Review, Tracking.
- `main/MainScreen.kt`: four-tab shell. Send is wired. Recipients and Settings are "Coming soon". Tapping a recipient on Home deep-links into Send with the rate locked.
- `identity/`, `security/`: pre-existing, not touched. They hold the Connect auth client, the Keystore device key and the encrypted session store.
- `MainActivity.kt`: edge-to-edge. In debug builds only (`FLAG_DEBUGGABLE`), a successful passcode step jumps to Home using preview data.

## Rules the code follows (keep them)

- Money is integer minor units. The client never computes fees, rates or balances. The fee and rate maths in `PreviewSendRepository` is fixture-only.
- The passcode uses the custom `NumberPad`, never the system keyboard.
- The debug-only preview completion must stay gated on `FLAG_DEBUGGABLE`.
- All colours, type, spacing and radius come from the generated tokens.

## How to build and run

- No `gradlew`. Use the cached Gradle: `JAVA_HOME=$(/usr/libexec/java_home) ~/.gradle/wrapper/dists/gradle-9.8.1-bin/*/gradle-9.8.1/bin/gradle --offline :app:assembleDebug`, then run `gradle --stop` afterwards.
- Run `gradle --stop` after builds. The host has been starved of CPU: load was 12-20, and the emulator showed ANRs when Gradle daemons were left running.
- Package `com.borderless.android.debug`, activity `com.borderless.android.MainActivity`.
- Last used device: `emulator-5558` (Pixel 9 AVD, 1080x2400). The adb binary is `~/Library/Android/sdk/platform-tools/adb`. Installing with `adb install -r` restarts the app at onboarding.
- Click-through to Send (screen coordinates):
  1. Tap Create account (540,2070), then the phone field (640,700).
  2. `input text 911223344`, then tap Continue (540,2230).
  3. `input text 123456` for the code.
  4. Tap the passcode "5" key (540,1720) six times, then six more times to confirm.
  5. On Home, tap Send money (540,790).
- The emulator has no soft keyboard, so typed digits only work through `adb shell input text`.
- Do not touch the user's iOS Simulator (iPhone 18 Pro). I installed the prebuilt `Borderless.app` onto it once during the comparison.

## Verified on screen

Welcome, Phone, OTP, Passcode (fill and mismatch states), Home, and the Send flow (amount with live quote, recipients, review with purpose picker, tracking to Delivered). The real flags show on Home and in the Send summary pill.

Not exercised on screen: the country sheet, the resend countdown reaching zero, the large or first-transfer warning card, rate expiry, Cancel, and error states.

## Remaining work, rough priority

1. **Commit** (see above), on a branch.
2. **Real data:** replace `PreviewHomeRepository` and `PreviewSendRepository` with Connect clients over `proto/`, and connect real account creation and login to `identity/`.
3. **Recipients tab and Add recipient:** name verification on the account, rail picker (telebirr, CBE Birr, bank), as in iOS `AddRecipientView`.
4. **Settings tab:** security, language, account.
5. **Reducer unit tests:** `reduce()` is pure, but there is no `src/test` source set yet.
6. **Welcome and onboarding gaps:** the language chip does nothing, there is no Apple or Google sign-in, and the country sheet has no search.
7. **Home actions** `AddMoney`, `Convert` and the services strip are no-ops.
8. **Polish and checks:** the "•••" mask renders widely spaced in Manrope. Check dark mode and large font scales. Check TalkBack labels on the new screens.
9. **`runCatching` in `SendMvi`** also swallows `CancellationException`. Rethrow it when wiring the real repository.

## iOS references used for parity

`ios/Borderless/Features/Send/*` (`SendState`, `AmountView`, `RecipientsView`, `ReviewView`, `TrackerView`), `Features/Home`, `Features/Onboarding`, and the `BorderlessUI` package (`FlagIcon`, `NumberPad`, `PinDots`, `PrimaryButton`).
