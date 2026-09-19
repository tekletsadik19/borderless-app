# ios

**Status: not yet implemented.** No Xcode project exists yet.

Native iOS app (Swift/SwiftUI). See `docs/architecture/ARCHITECTURE.md`
"Mobile Architecture" for the architecture pattern (MVVM + hand-rolled
unidirectional state), networking (Connect-Swift over the shared
`proto/` contracts), i18n approach (4 languages, Ge'ez script handling),
biometrics/device-binding, and the full third-party SDK list (Factory,
Kingfisher, GRDB, Sentry, Amplitude, Sumsub, etc.).

## Planned layout

```
ios/
  Borderless.xcodeproj
  Borderless/                        # app target
  Packages/BorderlessUI/              # local Swift package, design system
  Packages/BorderlessNetworking/       # Connect-Swift generated clients + wrappers
  fastlane/                           # match, gym, pilot lanes
```

## Before starting

Requires Xcode. Requires `proto/` to have at least the `identity`,
`quotes`, `transfers`, `recipients` contracts defined and `buf
generate` run, so the app can be scaffolded against generated Swift
client stubs rather than hand-written networking code — see
`docs/architecture/ARCHITECTURE.md` "Phased Build Sequence" Month 1.
