import BorderlessNetworking
import BorderlessUI
import SwiftUI
import UserNotifications

@main
struct BorderlessApp: App {
    @UIApplicationDelegateAdaptor(QuickActionAppDelegate.self) private var appDelegate
    @State private var model = AppModel(
        store: BorderlessApp.makeStore(),
        biometrics: LocalBiometricAuthenticator(),
        identity: StubIdentityClient(),
        permissions: BorderlessApp.makePermissions(),
        profile: StubProfileClient(),
        kyc: StubKycClient(),
        apple: BorderlessApp.makeApple(),
        notifier: LocalTransferNotifier()
    )
    @State private var router: NotificationRouter?

    private static func makeStore() -> any SessionStore {
        let store = KeychainSessionStore()
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_RESET_SESSION") { store.clear() }
        // Design review: start already signed in (verified, no Face ID prompt).
        if ProcessInfo.processInfo.arguments.contains("-DEBUG_SEED_SESSION") {
            try? store.save(StoredSession(userID: "debug-user", languageRaw: AppLanguage.deviceDefault.rawValue, biometricsEnabled: false, verification: .verified))
        }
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

    init() {
        LaunchTimer.report("app-init")
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-DEBUG_ICON_CHECK") { Task { @MainActor in PhDiagnostics.run() } }
        #endif
    }

    var body: some Scene {
        WindowGroup {
            AppRootView(model: model)
                .modifier(AppearanceApplier())
                .task {
                    guard router == nil else { return }
                    let router = NotificationRouter { [model] route in model.pendingRoute = route }
                    self.router = router
                    UNUserNotificationCenter.current().delegate = router
                    appDelegate.onQuickAction = { [model] action in model.pendingQuickAction = action }
                    if let launch = appDelegate.launchQuickAction { model.pendingQuickAction = launch }
                }
        }
    }
}
