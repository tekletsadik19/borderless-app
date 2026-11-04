import BorderlessNetworking
import BorderlessUI
import SwiftUI
import UserNotifications

@main
struct BorderlessApp: App {
    @UIApplicationDelegateAdaptor(QuickActionAppDelegate.self) private var appDelegate
    @State private var model: AppModel
    @State private var router: NotificationRouter?

    private static func makeStore() -> any SessionStore {
        let store = KeychainSessionStore()
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_RESET_SESSION") { store.clear() }
        // So a UI test always starts with the Savings invitation showing.
        if ProcessInfo.processInfo.arguments.contains("-UITEST_RESET_PROMO") { UserDefaults.standard.removeObject(forKey: "savings.promo.dismissed") }
        // Design review: start already signed in (verified, no Face ID prompt).
        if ProcessInfo.processInfo.arguments.contains("-DEBUG_SEED_SESSION") {
            // -DEBUG_VERIFICATION notStarted|pending shows Home before verification.
            let args = ProcessInfo.processInfo.arguments
            let status = args.firstIndex(of: "-DEBUG_VERIFICATION").flatMap { args.indices.contains($0 + 1) ? VerificationStatus(rawValue: args[$0 + 1]) : nil } ?? .verified
            try? store.save(StoredSession(userID: "debug-user", languageRaw: AppLanguage.deviceDefault.rawValue, biometricsEnabled: false, verification: status, firstName: "Tekle", lastName: "Tesfa"))
        }
        #endif
        return store
    }

    /// The real identity service when an auth URL is configured, else the
    /// in-memory stub. Release builds read `BorderlessAuthURL` from Info.plist
    /// and accept https only; Debug builds also take `-AUTH_BASE_URL <url>`
    /// (e.g. http://127.0.0.1:8081 for `docker compose up`).
    private static func makeIdentity() -> any IdentityClient {
        var raw = Bundle.main.object(forInfoDictionaryKey: "BorderlessAuthURL") as? String
        var allowInsecure = false
        #if DEBUG
        if let override = UserDefaults.standard.string(forKey: "AUTH_BASE_URL") { raw = override; allowInsecure = true }
        #endif
        guard let raw, !raw.isEmpty, let url = URL(string: raw), let scheme = url.scheme?.lowercased(),
              scheme == "https" || (allowInsecure && scheme == "http") else { return StubIdentityClient() }
        return RealIdentityClient(client: ConnectTransport.client(baseURL: url))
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
        BorderlessFonts.applyChrome()
        // Built here, not as a property default, so Siri can reach it too: the
        // system may launch the app only to run an intent, with no view yet.
        let model = AppModel(
            store: BorderlessApp.makeStore(),
            biometrics: LocalBiometricAuthenticator(),
            identity: BorderlessApp.makeIdentity(),
            permissions: BorderlessApp.makePermissions(),
            profile: StubProfileClient(),
            kyc: StubKycClient(),
            apple: BorderlessApp.makeApple(),
            notifier: CompositeTransferNotifier(notifiers: [LocalTransferNotifier(), TransferLiveActivityNotifier()])
        )
        _model = State(initialValue: model)
        SiriBridge.shared.attach(model)
        TransferActionBridge.shared.attach { [model] id in await model.send.cancelFromOutside(transferID: id) }
        #if DEBUG
        // Design review: -DEBUG_SIRI send:<recipientID> | addMoney | rateAlerts files the request an intent would.
        let args = ProcessInfo.processInfo.arguments
        if let index = args.firstIndex(of: "-DEBUG_SIRI"), args.indices.contains(index + 1) {
            let value = args[index + 1]
            // send:<recipient id>[:<euros>]
            if value.hasPrefix("send:") {
                let parts = value.dropFirst(5).split(separator: ":", maxSplits: 1).map(String.init)
                let amount = parts.dropFirst().first.flatMap(Double.init).flatMap { SiriAmount(amount: $0, currency: .eur) }
                SiriBridge.shared.open(.send(recipientID: parts.first ?? "", amount: amount))
            }
            else if value == "addMoney" { SiriBridge.shared.open(.addMoney) }
            else if value == "rateAlerts" { SiriBridge.shared.open(.rateAlerts) }
        }
        #endif
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-DEBUG_ICON_CHECK") { Task { @MainActor in PhDiagnostics.run() } }
        #endif
    }

    var body: some Scene {
        WindowGroup {
            AppRootView(model: model)
                .duoFrameForReview()
                // Widgets, Control Center and the Live Activity open the app by link.
                .onOpenURL { url in
                    switch DeepLink(url) {
                    case .send: model.pendingQuickAction = .send
                    case .addMoney: model.pendingQuickAction = .addMoney
                    case .receipt(let id): model.pendingRoute = .transfer(id: id)
                    case nil: break
                    }
                }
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
