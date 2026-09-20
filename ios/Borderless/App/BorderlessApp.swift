import BorderlessNetworking
import SwiftUI

@main
struct BorderlessApp: App {
    @State private var model = AppModel(
        store: BorderlessApp.makeStore(),
        biometrics: LocalBiometricAuthenticator(),
        identity: StubIdentityClient(),
        permissions: BorderlessApp.makePermissions(),
        profile: StubProfileClient(),
        kyc: StubKycClient(),
        apple: BorderlessApp.makeApple()
    )

    private static func makeStore() -> any SessionStore {
        let store = KeychainSessionStore()
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_RESET_SESSION") { store.clear() }
        #endif
        return store
    }

    private static func makeApple() -> any AppleAuthorizer {
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_FAKE_APPLE") { return FakeAppleAuthorizer() }
        #endif
        return SystemAppleAuthorizer()
    }

    private static func makePermissions() -> any PermissionsClient {
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_FAKE_PERMISSIONS") { return GrantingPermissionsClient() }
        #endif
        return SystemPermissionsClient()
    }

    init() { LaunchTimer.report("app-init") }

    var body: some Scene {
        WindowGroup {
            AppRootView(model: model)
        }
    }
}
