# Android UI handoff (2026-12-20, end of session 4)

Start here in a new chat. It records what the Android Compose app is, how it was built, how to run it, and what is left.

## Goal

The Android app looked "a million miles away" from iOS (stock Material3, no tokens, system keyboard for the PIN). The goal is iOS-level polish on the same design system, the way Revolut does it: one set of tokens, custom components, motion and haptics, and no stock Material components.

## State

Branch `android-ui-parity`, **pushed**, PR #132 (https://github.com/tekletsadik19/borderless-app/pull/132). GitHub Actions is blocked by billing, so verify locally: `gradle :app:testDebugUnitTest :app:assembleDebug`, plus `python3 tools/strings/generate.py --check` and `python3 tools/help/generate.py --check`.

The working tree still holds the user's own edits that are not part of this work (`android/README.md`, `android/app/src/main/res/values/strings.xml` (hand-edited, so `tools/strings/generate.py --check` fails on it; do NOT run the generator), `widget/RateWidgetGuide.kt`, backend `identity-auth` (`README.md`, `internal/attest/*`, `auth/model.go`, `auth/service.go`, `postgres/store.go`), `ios/Borderless/App/BorderlessApp.swift`, `ios/BorderlessUITests/LiveAuthUITests.swift`, `proto/buf.gen.yaml`, `docs/architecture/ARCHITECTURE.md`). Never stage those. Stage explicit paths only (`android/app/src`, `android/tools/strings`, `tools/help`, workflow, gradle files). An old `stash@{0}` is not ours.

### Ported from iOS this session (each has a Preview repository, a model, screens, and JVM tests)

| Area | Package | iOS source |
|---|---|---|
| Add money, Convert, Add a currency, wallet (credit/convert/debit/refund) | `wallet/` | `Features/Wallet` |
| Profile, identity verification (KYC), Premium | `profile/`, `settings/PremiumPage.kt` | `Features/Profile`, `Premium` |
| Help center (generated content), Report a problem | `help/` | `Features/Help` |
| Recurring sends, Rate alerts | `recurring/`, `rates/` | `Features/Recurring`, `Rates` |
| Family pot | `pot/` | `Features/FamilyPot` |
| Card | `card/` | `Features/Card` |
| Split a send | `split/` | `Features/Split` |
| Pay a bill | `bills/` | `Features/BillPay` |
| Savings (two-phase moves, biometric confirm, chart) | `savings/` | `Features/Savings` |

All of these use `services/ServicePage.kt` (`ServicePage`, `ServiceField`, `ServiceAmountField`, `ServiceChip`, `ServiceTile`, `ServiceGroup`, `ServiceDivider`, `ServiceEmpty`, `ServiceCard`, `ServiceStepper`, `ServiceSummaryLine/Card`, `ServiceHairline`) inside a `BFlow`. `MainScreen` holds `service` (saved state) and a `when` that opens the flow for a `HomeService`.

## Session 4: what changed (all pushed to `android-ui-parity`, latest `99e1d5c`)

Real over Connect, with the signed-in bearer token (`AuthRepository.validAccessToken()` refreshes when under 60s are left; pass the lambda by name: `token = { ... }`):
- **Recipients**: `recipients/ConnectRecipientsClient.kt` (list, name check, add, rename, remove). Verified on the emulator, persists across relaunch.
- **Wallet**: `wallet/ConnectWalletClient.kt` (balances, history, top-up, convert, debit, refund; refreshes after every move; EUR and USD always shown, 0 for a new account). `MainScreen(walletRepository = ...)`, wired in `MainActivity`. Verified: new account shows 0, a 100 EUR bank top-up survives a relaunch. Convert, debit and refund were not run live. `WalletFailure(insufficientFunds)`.
- Wiring pattern for the next client: copy `ConnectWalletClient` (https only, `ProtocolClient(ConnectOkHttpClient(okHttp), ProtocolClientConfig(host, GoogleJavaLiteProtobufStrategy(), NetworkProtocol.CONNECT, ioCoroutineContext = Dispatchers.IO))`, `unwrap()` via `success {}` / `failure {}`), take it as a nullable param on `MainScreen`, build it in `MainActivity` with `remember(auth)`.
- Savings is still a preview, so a Savings move debits the real wallet while the Savings balance stays local (mismatch until Savings is real; iOS `RealWalletClient` leaves savings moves to the Savings service).

Other work:
- **Phone validation** with libphonenumber per country; **androidx.fragment pinned 1.8.9** (permission launchers crashed on notifications, camera, microphone).
- **Rate widget** redesign: Manrope text drawn into bitmaps (`widget/TextBitmap.kt`, launchers cannot load app fonts), tinted in XML, one cell tall, 4 other currencies, gradient Send pill. Not checked in dark mode or on the Samsung.
- **Launcher shortcuts** (`shortcuts/AppShortcuts.kt`, iOS App Intents equivalent): Send money, Add money, and the 2 latest recipients; a locked app drops the request; sign-out clears them. Assistant App Actions (voice) not built.
- **Backend fix, separate PR #133** (`fix/compliance-screening-vault`, not merged): compliance `newScreeningService` used the plain store instead of the vault-backed one, so every recipient add failed with UNAVAILABLE. The live stack runs the fixed image; a stack built from `main` needs that PR.

## Next steps (start here)

1. **Quotes and transfers over Connect** (mirror iOS `RealQuotesClient`, `RealTransfersClient` in `ios/Packages/BorderlessNetworking/Sources/BorderlessNetworking/`; generated clients in `proto/gen/kotlin/com/borderless/{quotes,transfers}/v1`). Replace `PreviewSendRepository` so Send uses live rates and posts a real transfer; then Home's transfer list.
2. **Profile after sign-in**: Home still shows the preview user ("Selam Dawit") and no phone after a session resume. Load the real profile.
3. **Real Savings client** (removes the wallet/Savings mismatch), then bills, split, card, pot, recurring, rates, KYC, chat (each is still a `Preview*Repository`).
4. **Re-test on the user's Samsung `R5GYB4MP48H`** (was unplugged): notification Allow fix, new widget (also dark mode), sign-in and resume, camera, biometrics.
5. The user mentioned an "appbar issue" on some screen and said to let it slide; ask which screen and for a screenshot if it comes up.
6. Open items: `rate_widget_description` string is stale ("what a few common amounts become"; changing it means `keys.json`, which conflicts with the user's `strings.xml` edit); iOS widget still shows 50/100/200 EUR amounts; Play Integrity (needs a Google Cloud project number and a server verifier); real SMS delivery; Google sign-in; PR #133 awaits the user's merge decision.

## Older next steps (from session 3)

1. **Home extras**: done, including the frozen-account notice. Live-transfer card, holiday campaign and invite promos are in `home/HomeBanners.kt` (preview data is unverified, so they only show once verified). The Invite promo opens the Invite friends page (code, terms, share chooser); Settings has the Rewards group (Invite friends, Rewards) on preview data.
2. **Activity "See all"** (`ActivityViews.swift`: summary, grouped by month, receipt) and the transfer receipt.
4. **Chat Pay** is ported in `chatpay/` (list, threads, groups, transfer, request, bill-photo and voice-note cards, request money, decline, pay a bill from a photo; Home money-request notice; Recipients messages button). Voice notes really record (MediaRecorder, RECORD_AUDIO) and play back. Missing vs iOS: typing indicator is a static dots row, real `chatpay` Connect client.
6. **Real data**: replace the `Preview*Repository` classes with Connect clients over `proto/borderless/*/v1`. Needs a running backend and a real session; Play Integrity attestation was never tested.
7. Checks never done: TalkBack pass, tablet widths, biometric lock and Savings confirm on a device with an enrolled fingerprint, the camera flow on a physical device (on the emulator `TakePicturePreview` killed the process and returned to Welcome, because state is not persisted across process death in this preview build).

Tips:
- Compare with iOS by launching the simulator build with debug args: `-DEBUG_SEED_SESSION`, `-DEBUG_TAB_RECIPIENTS|SETTINGS`, `-DEBUG_OPEN_SEND`, `-DEBUG_SEND_STEP review|tracking`, `-DEBUG_OPEN_ADD_MONEY 100`, `-DEBUG_OPEN_CONVERT 100`, `-DEBUG_OPEN_SAVINGS`, `-DEBUG_OPEN_CHAT`, `-DEBUG_OPEN_RECURRING`, `-DEBUG_OPEN_POT`, `-DEBUG_OPEN_BILLS`, `-DEBUG_OPEN_SPLIT`, `-DEBUG_OPEN_CARD`, `-DEBUG_OPEN_RATES`, `-DEBUG_VERIFICATION notStarted|pending`.
- Help articles come from `tools/help/generate.py` (reads iOS `HelpContent.swift`; CI has a `--check` step).
- Strings: write new UI text as `TS("English")` in a scratch pass and convert with a small script that registers keys in `keys.json` (bare `TS("x")` becomes `stringResource(R.string.key)`; `TS("fmt %@", a)` becomes `stringResource(R.string.key, a)`; use the iOS catalog spelling `%@` and `%lld` so translations match). Key names are slugs of the English text and can collide: check `git diff -U0 android/tools/strings/keys.json | grep '^-'`. Keys starting with a digit or equal to a Java keyword need an `n_` prefix. Inside `stringResource(when ...)` keep branches as bare ids.
- Known cosmetic: Rate alerts "170" placeholder has odd letter spacing.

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
- `onboarding/`: Welcome (language chip opens the language sheet), Phone (country sheet with search), OTP, Passcode, then PersonalDetails, Verification (`VerifyFlow`), Biometrics and Notifications opt-ins (done, matches iOS). `OnboardingMvi` is the reducer. `BTextField` keeps a local `TextFieldValue` so fast typing (adb, IME) does not scramble digits.
- `home/`: `HomeScreen`, `HomeModels`, `PreviewHomeRepository`. Add money, Convert, Add a currency, Help and the service cards open a "Coming soon" sheet, as on iOS. The "New" tile opens Add recipient.
- `send/`: `SendModels` (domain, `SendRepository`, `PreviewSendRepository`), `Rails.kt` (all seven iOS rails plus cash-pickup locations), `SendMvi` (pure `reduce` plus effects), `SendScreen`.
- `recipients/`: `RecipientsRepository` (interface, `PreviewRecipientsRepository`), `RecipientsStore` (the list Home, Recipients and Send share), `RecipientEditorModel` (rail, account, name check, nickname, mirrors iOS), `RecipientsScreen` (search, Send again, swipe rows, detail sheet with rename and delete, add sheet).
- `settings/`: `SettingsScreen` (groups as on iOS), `SettingsComponents`, `ChangePasscode` (rules, model, `PasscodeRepository`, `PreviewPasscodeRepository`).
- `support/`: support chat (`ChatModels` with `StubChatClient` and `PrefsChatStore`, `ChatViewModel`, `ChatScreen`), opened from Settings > Chat with support. iOS builds its Chat Pay thread UI on the SwiftUI-only ExyteChat package, which cannot run on Android, so the bubbles, composer, delivery notes and retry are a Compose port of the same behaviour. Chat Pay lives in `chatpay/` (own Compose UI, no chat library: ExyteChat is SwiftUI-only).
- `services/`, `wallet/`, `profile/`, `help/`, `recurring/`, `rates/`, `pot/`, `card/`, `split/`, `bills/`, `savings/`: the iOS service flows (see the table under State).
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
- Emulator tips (session 4): Pixel AVD `emulator-5554`; adb `exec-out screencap -p > x.png` to look at the screen; `adb install -r` removes placed widgets and `adb uninstall` wipes the session (sign up again). The tunnel URL changes on every `cloudflared` restart, so rebuild with the new `-PborderlessBackendUrl`. If the emulator shows `device offline`, wait for `sys.boot_completed`.
- Last used device (session 3): `emulator-5558` (Pixel 9 AVD, 1080x2400). The adb binary is `~/Library/Android/sdk/platform-tools/adb`. Installing with `adb install -r` restarts the app at onboarding.
- Click-through to Send (screen coordinates):
  1. Tap Create account (540,2070), then the phone field (640,700).
  2. `input text 911223344`, then tap Continue (540,2230).
  3. `input text 123456` for the code.
  4. Tap the passcode "5" key (540,1720) six times, then six more times to confirm.
  5. On Home, tap Send money (540,790). Tabs sit at y=2250: Home x=135, Send 405, Recipients 675, Settings 945.
- The emulator has no soft keyboard, so typed digits only work through `adb shell input text`.
- Do not touch the user's iOS Simulator (iPhone 18 Pro). I installed the prebuilt `Borderless.app` onto it once during the comparison.

## Running against the real backend (identity works)

A debug build given an HTTPS backend URL signs up and logs in for real; without one it keeps the preview fixtures.

1. Start Docker Desktop, then from the repo root: `docker compose -f backend/docker-compose.yml -f backend/docker-compose.tunnel.yml --profile savings up --build -d`.
2. Tunnel it: `cloudflared tunnel --url http://127.0.0.1:8180` and copy the `https://*.trycloudflare.com` URL (it changes on every restart; see `docs/partner-demo.md`).
3. Build with it: `gradle :app:assembleDebug -PborderlessBackendUrl=https://<name>.trycloudflare.com` (or env `BORDERLESS_BACKEND_URL`). Release builds always have an empty URL.
4. The OTP is printed by identity-auth: `docker logs borderless-identity-auth-1 2>&1 | grep "simulated OTP" | tail -1`.

Verified on the emulator this way: new number to OTP to create passcode to account created (lands on "Tell us about you"), and the same number again to "Enter your passcode", wrong passcode refused with "That passcode isn't right. Try again.", right passcode to Biometrics. `OnboardingMvi` takes an `OnboardingBackend` (`RealOnboardingBackend` over `AuthRepository`); typed failures are `IdentityException(IdentityFailure)` as on iOS.

- Device attestation is `SimulatedDeviceAttester`: an Android Keystore ECDSA P-256 key, X.509 public key, signature over the backend's dev statement. This matches the **uncommitted** `identity-auth/internal/attest/attest.go` (Android branch), so it only works against a backend built with that change. Play Integrity replaces it.
- A saved session resumes straight to Home on launch. Identity, recipients and the wallet are real; the rest is still on fixtures after sign-in.
- `backend/Caddyfile.demo` was returning 404 for every path (`respond 404` runs before `reverse_proxy`); it is now wrapped in `route {}`.

## Verified on screen

Welcome, Phone, OTP, Passcode, Home, the Send flow, Recipients (list, Send again, Add recipient with live name check and save), Settings (all groups, Change passcode through to "Passcode changed", Appearance sheet, dark mode on Home, Sign out back to Welcome).

Also verified: the recipient detail sheet and rename mode, swipe-to-reveal actions, and the frozen notice on Send.

Not exercised on screen: delete, the country sheet search, biometric enable and lock (the emulator has no enrolled biometric), the large or first-transfer warning card, rate expiry, Cancel, and error states. The reducers and models behind most of these are unit tested.

## What is still not real

1. **Real data.** `PreviewHomeRepository`, `PreviewSendRepository`, `PreviewRecipientsRepository` and `PreviewPasscodeRepository` are fixtures. Replace each with a Connect client over `proto/borderless/{recipients,quotes,transfers,wallet,identity}/v1`, and sign-up and login are now connected to `identity/` (see "Running against the real backend"); the other repositories still need clients, starting with recipients, then wallet, quotes and transfers (each needs the signed-in access token as a bearer header, as iOS `RealRecipientsClient` does). Rethrow `CancellationException` is already handled by `attempt {}` in `SendMvi`.
2. **Languages.** The Language setting is stored and shown, but there are no Amharic, Afaan Oromoo or Tigrinya strings yet, so the UI stays English. The sheet says so.
3. **Chat** is the Compose port of the iOS support chat with a stub desk (`StubChatClient`); it is not connected to `chat/v1`.
3. **Biometric unlock** is real (`BiometricPrompt`, strong class, locks when the app leaves the foreground) but is unverified on a device with an enrolled biometric. Unlock is app-level only; payment confirmation does not yet ask for it.
4. **Apple/Google sign-in** is not built. Android's equivalent is Google sign-in through Credential Manager and needs a Google Cloud client ID.
5. **Coming-soon destinations** (same as iOS where iOS says so): Terms, Privacy, Your data, the Home bell.
6. **Polish and checks still to do:** large font scales, TalkBack pass on the new screens (rows expose their swipe actions as custom accessibility actions), tablet widths.
7. **CI:** `.github/workflows/android-ci.yml` runs the generator checks, `buf generate`, unit tests and the debug build. It has never run (Actions is blocked) and the workflow itself is untested.

## iOS references used for parity

`ios/Borderless/Features/{Send,Main,Onboarding,Recipients,Settings}`, `Features/Settings/SettingsComponents.swift`, `Recipients/RecipientEditorModel.swift`, `RecipientsClient.swift` (`PayoutRail`, `CashPickupLocation`), and the `BorderlessUI` package.

- `MainActivity` provides `LocalActivityResultRegistryOwner` explicitly: the localized `LocalContext` is not an Activity, so without it any permission/picker launcher crashed (found on the notifications onboarding step).
