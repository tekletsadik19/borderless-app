# AI implementation handoff

Use this brief when taking an independent Borderless issue. It is intended to
keep parallel work isolated, reviewable, and consistent with the existing iOS
application.

## Working agreement

- Work in your own branch or worktree. Take exactly one issue per branch.
- Keep the change inside the issue's stated scope. Do not fold unrelated
  cleanup, refactors, or adjacent feature work into the branch.
- Do not touch the primary owner's active Send, wallet, or shared state-machine
  work. In particular, avoid `ios/Borderless/Features/Send/`,
  `ios/Borderless/Features/Wallet/`, transfer state/client code, and the
  primary-owned issues listed in [Reserved work](#reserved-work).
- Preserve existing uncommitted work. Before editing, inspect `git status` and
  avoid files already being changed by another owner; stop and coordinate if
  the issue cannot be completed without overlapping them.
- Add unit tests for every new non-view piece of logic. New or materially
  changed screens need the repository's snapshot coverage in all four supported
  languages (English, Amharic, Afaan Oromo, and Tigrinya).

## Safe issues to hand off

| Issue | Scope | Expected iOS location |
| --- | --- | --- |
| #18 Help center | New screens and bundled article content; one Settings entry | `ios/Borderless/Features/Help/` |
| #19 Report a problem | New support form; Settings entry and receipt-button connection only | `ios/Borderless/Features/Support/` |
| #20 Change passcode | Reuse onboarding passcode screens; Settings entry and identity client | Settings plus identity-related code |
| #29 Rate alerts | New screens that read rates; Home tile | New feature files plus Home tile |
| #31 Referral and rewards | New screens only; no money logic | New feature files plus Settings entries |
| #34 Unleash client | Replace the small feature-flags client and update `FeatureFlags.swift` | `ios/Borderless/Features/Main/FeatureFlags.swift` |
| #33 Translations | String-catalog data only | `ios/Borderless/Resources/Localizable.xcstrings` |
| #22, #25, #32 (backend halves) | Go-only portions of their issues | `backend/services/...` |

Do #35 (QA and accessibility) last, after the screens it covers have stopped
changing. It belongs in `ios/BorderlessTests/` and should not be used as a
vehicle for feature changes.

## Reserved work

Keep these with the primary owner because they share the Send flow, wallet, or
state machine:

- #16 Recipients tab
- #23 Compliance status
- #24 Real pay-in
- #26 Recurring payments
- #27 Split payments
- #28 Family pot
- #30 Bill pay
- Chat Pay (iOS)

## iOS implementation rules

- Use the established pieces: `PrimaryButton`, `ScreenScaffold`, `BColor`,
  `BSpacing`, `Ph` icons, and `FeatureFlags` where applicable.
- Never hard-code colors. Use design-system tokens instead.
- Do not edit generated files, including
  `ios/Packages/BorderlessUI/Sources/BorderlessUI/Tokens.generated.swift` and
  `ios/Packages/BorderlessUI/Sources/BorderlessUI/PhosphorIcons.generated.swift`.
  Change the source instead, then regenerate:

  ```sh
  # After changing design/tokens.json
  python3 tools/tokens/generate.py

  # After changing design/icons/icons.json
  python3 tools/icons/generate.py --fetch
  ```

  The equivalent repository shortcuts are `make tokens` and `make icons`.
- After adding, removing, or moving iOS source files, regenerate the generated
  Xcode project:

  ```sh
  make ios-project
  # equivalent: (cd ios && xcodegen generate)
  ```

- Keep feature state in the project's established `State` / `Action` / pure
  reducer pattern, and inject external dependencies through protocols when new
  logic requires them.
- Use the single String Catalog for user-facing text; do not introduce
  hard-coded localized copy in views.
- Verify both light and dark mode, as well as large Dynamic Type where layout
  could be affected.

## Validate before handoff

From the repository root:

```sh
make ios-test       # unit and snapshot tests on iPhone 16
make ios-ui-test    # end-to-end UI tests; output in ios/UITestResults.xcresult
```

For intentional snapshot updates, record them and review the resulting images:

```sh
SNAPSHOT_RECORD=1 make ios-test
```

Run the focused tests while iterating, then the relevant command above before
handing the change back. For Go-only work, run the relevant service tests and
the repository checks appropriate to the changed service (at minimum,
`make backend-test`; also run `make backend-vet` and `make backend-lint` when
available).

## Device builds

To build the iOS app for a device under a different development team/bundle
identifier, pass `APP_BUNDLE_ID` as an Xcode build setting only. For example,
after generating the project:

```sh
cd ios
xcodebuild -project Borderless.xcodeproj -scheme Borderless \
  -destination 'id=<device-udid>' \
  APP_BUNDLE_ID=com.example.borderless build
```

Never override `PRODUCT_BUNDLE_IDENTIFIER`. It is used by package resource
bundles too, and overriding it breaks app icons and fonts on device builds.

This repository does not provide signing configuration or a scripted device
installation command. Once signing is configured, install with Xcode's Run
workflow (or the team's approved device-install process).

## Handoff checklist

- State the issue number and the files changed.
- State the tests and light/dark-mode checks performed, including anything not
  run and why.
- Call out any required follow-up, migration, snapshot update, or primary-owner
  integration point.
- Leave the branch/worktree ready for review; do not commit another owner's
  uncommitted changes.
