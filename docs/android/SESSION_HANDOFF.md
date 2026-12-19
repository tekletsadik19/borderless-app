# Android UI handoff (2026-12-19, end of session 2)

Start here in a new chat. It records what the Android Compose app is, how it was built, how to run it, and what is left.

## Goal

The Android app looked "a million miles away" from iOS (stock Material3, no tokens, system keyboard for the PIN). The goal is iOS-level polish on the same design system, the way Revolut does it: one set of tokens, custom components, motion and haptics, and no stock Material components.

## State

Everything is committed on local branch `android-ui-parity` (off `main`), **not pushed**. `git log --oneline` shows, oldest first:

1. design pipeline: flags, new Phosphor icons, Android token/icon output
2. Android UI on shared tokens (onboarding, home, send)
3. recipients, settings, bottom sheet, biometric lock, unit tests
4. fix: swipe-action label contrast in dark mode, handoff update
5. `ci: add Android unit-test and build workflow`
6. fix: recipient row subtitle wraps at large text
7. support chat (Compose port of the iOS support chat) with tests

The working tree still holds earlier edits that are not part of this work (backend `identity-auth`, `android/README.md`, `docs/architecture/ARCHITECTURE.md`, `ios/Borderless/App/BorderlessApp.swift`, `ios/BorderlessUITests/LiveAuthUITests.swift`, `proto/buf.gen.yaml`). Never stage those with Android work.

GitHub Actions has been blocked by a billing issue since 2026-12-07, so none of this has been through CI. The PR stack #124-#130 is held for the same reason.

## Next steps (start here)

PR #132 is open (branch `android-ui-parity`). CI will not run until billing is fixed, so run `gradle :app:testDebugUnitTest :app:assembleDebug` locally.

Done: strings pipeline with live language switch, NumberPad (round + plain), Home, Send review/tracking screens now match iOS (compared against a booted iOS simulator build).

Then, in this order unless told otherwise:

1. **Finish the iOS comparison** for screens not yet checked side by side: Recipients, Settings, onboarding phone/code/passcode, Send recipients step. Known gaps: no "Continue with Apple/Google" button on Welcome (Google needs a Cloud client ID); Home lacks the live-transfer card, money-request notice, savings card and promo banners.
2. **Chat Pay threads and groups** on the Recipients tab (iOS `ChatPay/ChatPayThreadView.swift`, 631 lines, voice messages included, built on the SwiftUI-only ExyteChat). Reuse `support/ChatScreen` bubbles.
3. **Real data**, once the user provides a running backend and a way to get a real session: replace the four `Preview*Repository` classes with Connect clients over `proto/borderless/{recipients,quotes,transfers,wallet,identity,chat}/v1`. Sign-up needs device attestation (Play Integrity); this was never tested.
4. Delete-recipient and country-search checks on the emulator, a TalkBack pass, tablet widths.
5. Identity verification (KYC), Premium, Help center, Report a problem, legal pages, Notifications, Add money, Convert. All are "Coming soon" today.

Tip: to compare with iOS, build it with `xcodebuild -scheme Borderless -destination 'id=<sim>'`, install, and launch with `-DEBUG_SEED_SESSION` for a signed-in Home.

## Strings pipeline
- Source: `android/tools/strings/keys.json` (resource name → English). Translations (am/om/ti) are read from the iOS catalog `Localizable.xcstrings` by English text.
- Never hand-edit `res/values*/strings.xml`. Add a key, then run `python3 tools/strings/generate.py` (`--check` in CI).
- The Language setting applies live (MainActivity provides a localized Context). Untranslated keys fall back to English.
- Model text uses `@StringRes` ids or `UiText` (design/UiText.kt; resolve at draw time). Still English by design: fixture/backend data (names, transfer status labels in Home fixtures), the stub support-chat replies, rail/brand names. Beware: key names are slugs of the English text, so two texts can collide (e.g. `Send` vs `Send %@`); check `git diff` of keys.json for changed values.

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

- `design/`: `BorderlessTheme.kt` (`BTheme.colors`, `bType`), `Components.kt` (buttons, OTP/PIN, `NumberPad`, avatars, flags, `Spinner`, `String.masked()`), `Fields.kt` (`BTextField`, `SearchField`, `ChoicePill`, `BSwitch`, `SwipeableRow`, `SkeletonBlock`), `Sheet.kt` (`BPage`: full-screen slide-in page with a back button and optional pinned footer; `BDialog`: small centered confirmation), `AppPrefs.kt` (device preferences: hide balances, appearance, language, biometrics, freeze, notifications). Generated: `Tokens.generated.kt`, `PhIcons.generated.kt`.
- `onboarding/`: Welcome (language chip opens the language sheet), Phone (country sheet with search), OTP, Passcode. `OnboardingMvi` is the reducer.
- `home/`: `HomeScreen`, `HomeModels`, `PreviewHomeRepository`. Add money, Convert, Add a currency, Help and the service cards open a "Coming soon" sheet, as on iOS. The "New" tile opens Add recipient.
- `send/`: `SendModels` (domain, `SendRepository`, `PreviewSendRepository`), `Rails.kt` (all seven iOS rails plus cash-pickup locations), `SendMvi` (pure `reduce` plus effects), `SendScreen`.
- `recipients/`: `RecipientsRepository` (interface, `PreviewRecipientsRepository`), `RecipientsStore` (the list Home, Recipients and Send share), `RecipientEditorModel` (rail, account, name check, nickname, mirrors iOS), `RecipientsScreen` (search, Send again, swipe rows, detail sheet with rename and delete, add sheet).
- `settings/`: `SettingsScreen` (groups as on iOS), `SettingsComponents`, `ChangePasscode` (rules, model, `PasscodeRepository`, `PreviewPasscodeRepository`).
- `support/`: support chat (`ChatModels` with `StubChatClient` and `PrefsChatStore`, `ChatViewModel`, `ChatScreen`), opened from Settings > Chat with support. iOS builds its Chat Pay thread UI on the SwiftUI-only ExyteChat package, which cannot run on Android, so the bubbles, composer, delivery notes and retry are a Compose port of the same behaviour. Chat Pay threads and groups on the Recipients tab are still not built.
- `main/`: `MainScreen` (four tabs, frozen notice, coming-soon sheet) and `AppLock.kt` (biometric lock when the app leaves the foreground).
- `security/`: `BiometricGate` (new), plus the pre-existing Keystore device key and encrypted session store.
- `identity/`: pre-existing Connect auth client, not wired into the UI yet.
- `MainActivity.kt`: a `FragmentActivity` (needed by `BiometricPrompt`), edge-to-edge, applies the Appearance preference. In debug builds only (`FLAG_DEBUGGABLE`) a confirmed passcode jumps to the signed-in shell with preview data; signing out starts a fresh onboarding.
- Tests: `app/src/test/.../` has 38 JVM tests (adds `ChatViewModelTest`) (Send reducer, recipient editor, passcode rules and change flow, onboarding, money formatting). Run `gradle :app:testDebugUnitTest`.

## Rules the code follows (keep them)

- **No bottom sheets, ever.** The user hates them. Content screens are `BPage` (full screen, back button, pinned footer), confirmations are `BDialog`. Never add `ModalBottomSheet` or a bottom-anchored panel. (iOS still uses `.sheet`; that is iOS's call.)

- Money is integer minor units. The client never computes fees, rates or balances. The fee and rate maths in `PreviewSendRepository` is fixture-only.
- The passcode uses the custom `NumberPad`, never the system keyboard.
- The debug-only preview completion must stay gated on `FLAG_DEBUGGABLE`.
- All colours, type, spacing and radius come from the generated tokens.

## How to build and run

- No `gradlew`. Use the cached Gradle: `JAVA_HOME=$(/usr/libexec/java_home) ~/.gradle/wrapper/dists/gradle-9.8.1-bin/*/gradle-9.8.1/bin/gradle :app:assembleDebug`, then run `gradle --stop` afterwards. Do not pass `--offline` any more: adding `androidx.biometric` needs artifacts that are not in the local cache, so the first build must be online.
- Run `gradle --stop` after builds. The host has been starved of CPU: load was 12-20, and the emulator showed ANRs when Gradle daemons were left running.
- Package `com.borderless.android.debug`, activity `com.borderless.android.MainActivity`.
- Last used device: `emulator-5558` (Pixel 9 AVD, 1080x2400). The adb binary is `~/Library/Android/sdk/platform-tools/adb`. Installing with `adb install -r` restarts the app at onboarding.
- Click-through to Send (screen coordinates):
  1. Tap Create account (540,2070), then the phone field (640,700).
  2. `input text 911223344`, then tap Continue (540,2230).
  3. `input text 123456` for the code.
  4. Tap the passcode "5" key (540,1720) six times, then six more times to confirm.
  5. On Home, tap Send money (540,790). Tabs sit at y=2250: Home x=135, Send 405, Recipients 675, Settings 945.
- The emulator has no soft keyboard, so typed digits only work through `adb shell input text`.
- Do not touch the user's iOS Simulator (iPhone 18 Pro). I installed the prebuilt `Borderless.app` onto it once during the comparison.

## Verified on screen

Welcome, Phone, OTP, Passcode, Home, the Send flow, Recipients (list, Send again, Add recipient with live name check and save), Settings (all groups, Change passcode through to "Passcode changed", Appearance sheet, dark mode on Home, Sign out back to Welcome).

Also verified: the recipient detail sheet and rename mode, swipe-to-reveal actions, and the frozen notice on Send.

Not exercised on screen: delete, the country sheet search, biometric enable and lock (the emulator has no enrolled biometric), the large or first-transfer warning card, rate expiry, Cancel, and error states. The reducers and models behind most of these are unit tested.

## What is still not real

1. **Real data.** `PreviewHomeRepository`, `PreviewSendRepository`, `PreviewRecipientsRepository` and `PreviewPasscodeRepository` are fixtures. Replace each with a Connect client over `proto/borderless/{recipients,quotes,transfers,wallet,identity}/v1`, and connect real sign-up and login to `identity/` (needs Play Integrity attestation on the device). This needs a running backend and could not be tested here, so it was not started. Rethrow `CancellationException` is already handled by `attempt {}` in `SendMvi`.
2. **Languages.** The Language setting is stored and shown, but there are no Amharic, Afaan Oromoo or Tigrinya strings yet, so the UI stays English. The sheet says so.
3. **Chat** is the Compose port of the iOS support chat with a stub desk (`StubChatClient`); it is not connected to `chat/v1`.
3. **Biometric unlock** is real (`BiometricPrompt`, strong class, locks when the app leaves the foreground) but is unverified on a device with an enrolled biometric. Unlock is app-level only; payment confirmation does not yet ask for it.
4. **Apple/Google sign-in** is not built. Android's equivalent is Google sign-in through Credential Manager and needs a Google Cloud client ID.
5. **Coming-soon destinations** (same as iOS where iOS says so): Verify identity (KYC), Premium, Help center, Report a problem, Terms, Privacy, Your data, Add money, Convert, Add a currency, the services strip. Chat Pay threads and groups on the Recipients tab are not built.
6. **Polish and checks still to do:** large font scales, TalkBack pass on the new screens (rows expose their swipe actions as custom accessibility actions), tablet widths.
7. **CI:** `.github/workflows/android-ci.yml` runs the generator checks, `buf generate`, unit tests and the debug build. It has never run (Actions is blocked) and the workflow itself is untested.

## iOS references used for parity

`ios/Borderless/Features/{Send,Main,Onboarding,Recipients,Settings}`, `Features/Settings/SettingsComponents.swift`, `Recipients/RecipientEditorModel.swift`, `RecipientsClient.swift` (`PayoutRail`, `CashPickupLocation`), and the `BorderlessUI` package.
