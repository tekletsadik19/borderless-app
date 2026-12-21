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

    /// A backend URL from Info.plist (`plistKey`, https only). Debug builds
    /// also take `-<defaultsKey> <url>` (e.g. http://127.0.0.1:8081 for
    /// `docker compose up`), where plain http is allowed.
    ///
    /// Staging and production put every service behind one gateway that
    /// routes by path, so a service without its own setting falls back to the
    /// single API address (`BorderlessAPIURL` / `-API_BASE_URL`).
    private static func backendURL(plistKey: String, defaultsKey: String) -> URL? {
        var raw = (Bundle.main.object(forInfoDictionaryKey: plistKey) as? String).flatMap { $0.isEmpty ? nil : $0 }
            ?? (Bundle.main.object(forInfoDictionaryKey: "BorderlessAPIURL") as? String)
        var allowInsecure = false
        #if DEBUG
        if let override = UserDefaults.standard.string(forKey: defaultsKey) ?? UserDefaults.standard.string(forKey: "API_BASE_URL") {
            raw = override; allowInsecure = true
        }
        #endif
        guard let raw, !raw.isEmpty, let url = URL(string: raw), let scheme = url.scheme?.lowercased(),
              scheme == "https" || (allowInsecure && scheme == "http") else { return nil }
        return url
    }

    /// The real identity service when an auth URL is configured
    /// (`BorderlessAuthURL` / `-AUTH_BASE_URL`), else the in-memory stub.
    private static func makeIdentity() -> any IdentityClient {
        guard let url = backendURL(plistKey: "BorderlessAuthURL", defaultsKey: "AUTH_BASE_URL") else { return StubIdentityClient() }
#if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-UITEST_FRESH_DEVICE") {
            return RealIdentityClient(client: ConnectTransport.client(baseURL: url), device: InMemoryDeviceIdentity())
        }
#endif
        return RealIdentityClient(client: ConnectTransport.client(baseURL: url))
    }

    /// The real Savings service when a URL is configured
    /// (`BorderlessSavingsURL` / `-SAVINGS_BASE_URL`) *and* sign-in is real,
    /// because every call is authenticated with the user's identity token.
    /// Otherwise the simulated one.
    private static func makeSavings(identity: any IdentityClient) -> (any SavingsClient)? {
        guard let real = identity as? RealIdentityClient,
              let url = backendURL(plistKey: "BorderlessSavingsURL", defaultsKey: "SAVINGS_BASE_URL") else { return nil }
        return RealSavingsClient(client: ConnectTransport.client(baseURL: url), token: { try await real.validAccessToken() })
    }

    /// The real Wallet service when a URL is configured
    /// (`BorderlessWalletURL` / `-WALLET_BASE_URL`), sign-in is real, *and* so is
    /// Savings. The two share one ledger account for the user's balance, and the
    /// real Savings service moves that money itself, so a real wallet next to the
    /// simulated Savings (or the reverse) would show a balance that does not add up.
    private static func makeWallet(identity: any IdentityClient, savings: (any SavingsClient)?) -> (any WalletClient)? {
        guard savings != nil, let real = identity as? RealIdentityClient,
              let url = backendURL(plistKey: "BorderlessWalletURL", defaultsKey: "WALLET_BASE_URL") else { return nil }
        return RealWalletClient(client: ConnectTransport.client(baseURL: url), token: { try await real.validAccessToken() })
    }

    /// The real quotes and transfers when both URLs are configured, recipients are real
    /// (`BorderlessQuotesURL` / `-QUOTES_BASE_URL`, `BorderlessTransfersURL` /
    /// `-TRANSFERS_BASE_URL`) *and* the wallet is real: the server pays a
    /// transfer from the real wallet, so against a simulated wallet the balance
    /// on screen would never move. Both or neither, so a quote is never real
    /// while the transfer that spends it is simulated.
    private static func makeSending(identity: any IdentityClient, wallet: (any WalletClient)?, recipients: (any RecipientsClient)?) -> (quotes: any QuotesClient, transfers: (any RecipientsClient) -> any TransfersClient)? {
        // The server pays only saved recipients, so real sending needs the real list.
        guard wallet != nil, recipients != nil, let real = identity as? RealIdentityClient,
              let quotesURL = backendURL(plistKey: "BorderlessQuotesURL", defaultsKey: "QUOTES_BASE_URL"),
              let transfersURL = backendURL(plistKey: "BorderlessTransfersURL", defaultsKey: "TRANSFERS_BASE_URL") else { return nil }
        let token: @Sendable () async throws -> String = { try await real.validAccessToken() }
        return (RealQuotesClient(client: ConnectTransport.client(baseURL: quotesURL), token: token),
                { recipients in RealTransfersClient(client: ConnectTransport.client(baseURL: transfersURL), recipients: recipients, token: token) })
    }

    /// The real recipients service when a URL is configured
    /// (`BorderlessRecipientsURL` / `-RECIPIENTS_BASE_URL`) and sign-in is real:
    /// every call is authenticated, and the list belongs to the signed-in user.
    private static func makeRecipients(identity: any IdentityClient) -> (any RecipientsClient)? {
        guard let real = identity as? RealIdentityClient,
              let url = backendURL(plistKey: "BorderlessRecipientsURL", defaultsKey: "RECIPIENTS_BASE_URL") else { return nil }
        return RealRecipientsClient(client: ConnectTransport.client(baseURL: url), token: { try await real.validAccessToken() })
    }

    /// The real identity verification (compliance's KYC front) when a URL is
    /// configured (`BorderlessKycURL` / `-KYC_BASE_URL`) and sign-in is real:
    /// every call acts on the signed-in user. Otherwise the stub vendor.
    private static func makeKyc(identity: any IdentityClient) -> any KycClient {
        guard let real = identity as? RealIdentityClient,
              let url = backendURL(plistKey: "BorderlessKycURL", defaultsKey: "KYC_BASE_URL") else { return StubKycClient() }
        return RealKycClient(client: ConnectTransport.client(baseURL: url), token: { try await real.validAccessToken() })
    }

    /// Bill pay, rewards and standing sends / rate alerts, each real when its URL is configured
    /// (`BorderlessBillPayURL` / `-BILLPAY_BASE_URL`, `BorderlessGrowthURL` / `-GROWTH_BASE_URL`,
    /// `BorderlessSchedulerURL` / `-SCHEDULER_BASE_URL`) and sign-in is real. Bill pay and the scheduler move the
    /// real wallet's money, so they also need it (and the scheduler the real recipients and quotes).
    private static func makeServices(identity: any IdentityClient, wallet: (any WalletClient)?, recipients: (any RecipientsClient)?, sending: Bool)
        -> (bills: (any BillPayClient)?, growth: (any GrowthClient)?, scheduler: ((any RecipientsClient, any QuotesClient) -> any (RecurringClient & RateAlertsClient))?) {
        guard let real = identity as? RealIdentityClient else { return (nil, nil, nil) }
        let token: @Sendable () async throws -> String = { try await real.validAccessToken() }
        let bills = wallet == nil ? nil : backendURL(plistKey: "BorderlessBillPayURL", defaultsKey: "BILLPAY_BASE_URL")
            .map { RealBillPayClient(client: ConnectTransport.client(baseURL: $0), token: token) as any BillPayClient }
        let growth = backendURL(plistKey: "BorderlessGrowthURL", defaultsKey: "GROWTH_BASE_URL")
            .map { RealGrowthClient(client: ConnectTransport.client(baseURL: $0), token: token) as any GrowthClient }
        var scheduler: ((any RecipientsClient, any QuotesClient) -> any (RecurringClient & RateAlertsClient))?
        if sending, recipients != nil, let url = backendURL(plistKey: "BorderlessSchedulerURL", defaultsKey: "SCHEDULER_BASE_URL") {
            scheduler = { recipients, quotes in
                RealSchedulerClient(client: ConnectTransport.client(baseURL: url), recipients: recipients,
                                    rate: { try await quotes.getQuote(send: .eur(10_000)).rate }, token: token)
            }
        }
        return (bills, growth, scheduler)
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
        let identity = BorderlessApp.makeIdentity()
        let savings = BorderlessApp.makeSavings(identity: identity)
        let wallet = BorderlessApp.makeWallet(identity: identity, savings: savings)
        let recipients = BorderlessApp.makeRecipients(identity: identity)
        let sending = BorderlessApp.makeSending(identity: identity, wallet: wallet, recipients: recipients)
        let services = BorderlessApp.makeServices(identity: identity, wallet: wallet, recipients: recipients, sending: sending != nil)
        let sendDependencies = SendDependencies.stubs(wallet: wallet, savings: savings, quotes: sending?.quotes, transfers: sending?.transfers,
                                                      recipients: recipients, bills: services.bills, growth: services.growth, scheduler: services.scheduler)
        let model = AppModel(
            store: BorderlessApp.makeStore(),
            biometrics: LocalBiometricAuthenticator(),
            identity: identity,
            permissions: BorderlessApp.makePermissions(),
            profile: StubProfileClient(),
            kyc: BorderlessApp.makeKyc(identity: identity),
            apple: BorderlessApp.makeApple(),
            sendDependencies: sendDependencies,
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
