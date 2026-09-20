import BorderlessNetworking

/// The app's dependencies, built once at launch. Features receive what
/// they need from here, so tests and previews can substitute any of it.
struct AppEnvironment {
    let identity: any IdentityClient

    /// Phase 2 scaffold: identity is still the stub. Issue #15 swaps in
    /// the Connect client against the real identity-auth service.
    static let live = AppEnvironment(identity: StubIdentityClient())
}
