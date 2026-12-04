# ios

Native iOS app (Swift/SwiftUI, iOS 17+). Architecture: see
`docs/architecture/ARCHITECTURE.md` "Mobile Architecture".

## Status

Scaffold (issue #7): design tokens, onboarding flow (welcome, language, phone or
email, OTP, PIN create and confirm) against a **stub** identity client,
generated Connect-Swift clients for every proto, unit and snapshot tests.
Wiring the real backend is issue #15. Not yet done: fastlane `beta`
(needs Apple credentials), Noto Sans Ethiopic bundling (iOS ships its own
Ethiopic font; verify on device before deciding), Amharic/Oromo/Tigrinya
copy reviewed by native speakers (current strings are a first draft).

## Startup flow

```
launch -> splash
  no session:  welcome (hero, language chip)
               -> Continue with Apple | Create account | Log in
               -> phone + country -> code (resend countdown)
               -> new user:  create passcode -> confirm
                             -> personal details (name, date of birth 18+, country)
                             -> identity verification (skippable):
                                document type -> photo -> selfie -> decision
                  returning: enter passcode  (or "Forgot passcode?" -> set a new one)
               -> Face ID opt-in -> notifications opt-in -> app
  session:     lock screen (Face ID / device passcode) -> app
app: Home | Send | Recipients | Settings (language, sign out)
```

- **Sign in with Apple** replaces phone + code: the app gets Apple's identity
  token (with a nonce whose SHA-256 Apple signs into the token), the backend
  verifies it and returns the same pre-auth token as the code path.
- **Forgot passcode** re-verifies (already done to reach the screen), then sets
  a new passcode via `ResetPin`, which ends every other session.
- **Identity verification** runs against a simulated vendor. A last name of
  "Review" or "Reject" forces those outcomes. Skipping is remembered and Home
  shows a "Verification needed" card until it is done.
- On a device the photo steps use the system camera; in the Simulator (no
  camera) "Take photo" supplies a placeholder image so the flow stays testable.
- The session (user id, language, Face ID and verification flags; no secrets)
  lives in the Keychain. Unlock is biometric because the server accepts a PIN
  only together with a fresh one-time code.

Not built yet: the real Connect clients (everything still runs on stubs, see
issue #15), Sign in with Apple has not been exercised against a real Apple ID
(it needs a signed build with the capability), the device camera path is
untested, and the profile and KYC backends do not exist (the app talks to
stubs behind `ProfileClient` / `KycClient`).

Try it: the stub accepts code `123456` for any number. Sign out, then Log in
with the same number to exercise the returning-user and forgot-passcode paths.

## Running against the local backend

Everything runs on simulators by default. To use the real services, start the
stack (`docker compose -f backend/docker-compose.yml --profile savings up --build -d`)
and launch a Debug build with:

```
-AUTH_BASE_URL http://127.0.0.1:8081 -SAVINGS_BASE_URL http://127.0.0.1:8082 -WALLET_BASE_URL http://127.0.0.1:8083 \
-QUOTES_BASE_URL http://127.0.0.1:8084 -TRANSFERS_BASE_URL http://127.0.0.1:8085 \
-RECIPIENTS_BASE_URL http://127.0.0.1:8086 -KYC_BASE_URL http://127.0.0.1:8088
```

- Sign-in is real once `-AUTH_BASE_URL` is set; the one-time code is in the
  identity-auth log (`docker compose ... logs identity-auth`).
- Savings and the wallet are real **together or not at all**. They share one
  ledger balance and the real Savings service moves that money itself, so a real
  wallet next to simulated Savings (or the reverse) would not add up. The wallet
  is used only when `-SAVINGS_BASE_URL` is set too, and both need real sign-in
  (every call carries the user's access token).
- **Sending** is real when `-QUOTES_BASE_URL` and `-TRANSFERS_BASE_URL` are set
  as well (both, with the real wallet and real recipients: the server pays only
  recipients the sender saved). The quote comes from quotes-fx and the
  transfer runs as a saga that takes the money from the wallet, pays the recipient
  through a simulated partner and puts the money back if anything fails. The app
  then neither debits nor refunds the balance itself (it only reloads it), and
  the only way to pay is the balance: add money first.
- **Recipients** are real when `-RECIPIENTS_BASE_URL` is set (with real
  sign-in): saved on the server, with the name checked against the (simulated)
  payout partner. Numbers ending in `00` are unknown accounts, as in the stub.
- **Identity verification** is real when `-KYC_BASE_URL` is set (with real
  sign-in): photos go to the compliance service, which passes them to the KYC
  vendor through partner-adapters. Locally the vendor is simulated and decides
  by last name like the stub ("Review", "Reject", "Retry"); with Sumsub sandbox
  credentials it is Sumsub, and the decision may arrive later.
- A new user's wallet starts empty: use Add money first. Top-ups come from a
  simulated bank or card partner, so no real money moves.
- A device key is bound to one account. Signing up a second account on the same
  simulator is refused ("This phone is already linked to another account");
  reset with `xcrun simctl keychain <device> reset`.
- Against staging or production, one address is enough: every service sits
  behind the API gateway, which routes by path. Set `BorderlessAPIURL` in
  Info.plist (or `-API_BASE_URL https://api…` in a Debug build); a service's
  own setting, when present, still wins.
- Release builds read `BorderlessAuthURL`, `BorderlessSavingsURL` and
  `BorderlessWalletURL`, `BorderlessQuotesURL`, `BorderlessTransfersURL` and
  `BorderlessRecipientsURL` and `BorderlessKycURL` from Info.plist (https only).

## Look and feel

- One layout for every screen (`ScreenScaffold`): fixed top bar, heading,
  content, and a footer pinned above the keyboard.
- One type scale and palette from `design/tokens.json`. Amharic and Tigrinya
  use bundled Noto Sans Ethiopic (OFL, subset) so both scripts share a sans
  voice; without it iOS falls back to a serif face.
- Icons are **Phosphor** (MIT, one family for iOS and Android, six weights),
  not SF Symbols. Declare icons in `design/icons/icons.json` and run
  `make icons`: it vendors the SVGs, builds the asset catalog and the
  `PhIcon` enum. Use `Ph(.house, .fill, size: 24)`. Convention: bold for small
  UI glyphs, regular for illustrations, fill for the selected tab. The one
  exception is Apple's own logo on the Sign in with Apple button.
- Flags are vector drawings (`FlagIcon`), not emoji.

## Layout

```
project.yml                     XcodeGen spec: the source of truth for the project
Borderless/                     app target
  App/                          entry point, dependency container
  Features/Onboarding/          state + pure reducer, view model, one view per step
  Resources/                    asset catalog, Localizable.xcstrings (en, am, om, ti)
BorderlessTests/                reducer tests + multi-language snapshot tests
Packages/BorderlessUI/          design system: generated tokens, buttons, PIN keypad, language picker
Packages/BorderlessNetworking/  domain client protocols + stubs; BorderlessAPI = generated Connect clients
fastlane/                       test lane (works), beta lane (skeleton)
```

`Borderless.xcodeproj` is generated and git-ignored: run `make ios-project`.

## Commands (from the repo root)

```
make ios-project     # generate the Xcode project (needs: brew install xcodegen)
make ios-test        # unit + snapshot tests on the iPhone 16 simulator
make ios-ui-test     # drive the real app end to end, screenshots in the xcresult
make tokens          # regenerate design tokens after editing design/tokens.json
make icons           # fetch/regenerate Phosphor icons after editing design/icons/icons.json
make proto-gen       # regenerate Connect-Swift (and Go) from proto/
```

Try it: run the app; the stub accepts the code `123456`.

## Patterns

- **State**: each feature has a `State` struct, an `Action` enum and a pure
  `reduce(&state, action) -> Effect?`. The `@Observable` view model executes
  effects and feeds results back as actions. Views only render state and
  send actions, so every transition is unit-tested without UI.
- **Dependencies**: features depend on protocols (`IdentityClient`); the app
  wires concrete ones in `AppEnvironment`.
- **Design tokens**: edit `design/tokens.json`, run `make tokens`; CI fails
  if generated code is stale. Android reads the same file.
- **i18n**: one String Catalog, four languages. Language names are shown in
  their own script. Ge'ez text runs 20-40% wider, so layouts wrap and the
  snapshot tests render every screen at large Dynamic Type.

## Snapshot tests

References live in `BorderlessTests/__Snapshots__` and are recorded on
iPhone 16 / iOS 18.6. After an intentional UI change:
`SNAPSHOT_RECORD=1 make ios-test`, then review and commit the images.
