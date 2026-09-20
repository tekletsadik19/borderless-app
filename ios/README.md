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
  no session:  welcome (hero, language chip) -> Create account | Log in
               -> phone + country -> code (resend countdown)
               -> new user:  create passcode -> confirm
                  returning: enter passcode
               -> Face ID opt-in -> notifications opt-in -> app
  session:     lock screen (Face ID / device passcode) -> app
               (straight in if the user declined Face ID)
app: Home | Send | Recipients | Settings (language, sign out)
```

Language is a chip on the welcome screen (defaults to the device language,
else English), not a forced step. The session (user id, language, Face ID
flag; no secrets) lives in the Keychain. Unlock is biometric because the
server accepts a PIN only together with a fresh one-time code. Not built:
"Continue with Apple/Google" (needs backend token verification and Apple
credentials).

Try it: the stub accepts code `123456` for any number. Sign out, then Log in
with the same number to exercise the returning-user passcode path.

## Look and feel

- One layout for every screen (`ScreenScaffold`): fixed top bar, heading,
  content, and a footer pinned above the keyboard.
- One type scale and palette from `design/tokens.json`. Amharic and Tigrinya
  use bundled Noto Sans Ethiopic (OFL, subset) so both scripts share a sans
  voice; without it iOS falls back to a serif face.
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
