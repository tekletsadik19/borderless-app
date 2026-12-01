import BorderlessNetworking
import Foundation
import Observation

/// Top-level app state: which of the four startup phases is showing.
/// Launching -> (no session) onboarding | (session) locked -> main.
@MainActor
@Observable
final class AppModel {
    enum Phase: Equatable { case launching, onboarding, locked, main }

    private(set) var phase: Phase = .launching
    private(set) var session: StoredSession?
    private(set) var onboarding: OnboardingViewModel!
    private(set) var unlockFailed = false
    private(set) var send: SendViewModel
    /// The one place this app asks "is the account frozen?" — previously
    /// mirrored independently in three views via `@AppStorage`, which could
    /// show one screen a stale answer relative to another. Now there is
    /// exactly one value, synced once at launch and updated by `setFrozen`.
    private(set) var frozen = false

    private let store: any SessionStore
    private let biometrics: any BiometricAuthenticator
    private let identity: any IdentityClient
    private let permissions: any PermissionsClient
    private let profile: any ProfileClient
    private let kyc: any KycClient
    private let apple: any AppleAuthorizer
    private let sendDependencies: SendDependencies
    private let notifier: any TransferNotifier
    /// A tapped notification waiting for the main screen to open it.
    var pendingRoute: NotificationRoute?
    /// A Home Screen long-press quick action waiting for the main screen to open it.
    var pendingQuickAction: HomeQuickAction?
    /// What Siri, Spotlight or Shortcuts asked to open, waiting for the main screen.
    var pendingSiriRequest: SiriRequest?
    private let splashDuration: Duration

    /// The language the UI is shown in: the onboarding choice until an
    /// account exists, then the saved one.
    var language: AppLanguage {
        phase == .onboarding || session == nil ? onboarding.state.language : (session?.language ?? .english)
    }

    init(
        store: any SessionStore,
        biometrics: any BiometricAuthenticator,
        identity: any IdentityClient,
        permissions: any PermissionsClient = GrantingPermissionsClient(),
        profile: any ProfileClient = StubProfileClient(latency: .zero),
        kyc: any KycClient = StubKycClient(latency: .zero),
        apple: any AppleAuthorizer = FakeAppleAuthorizer(),
        sendDependencies: SendDependencies = .stubs(),
        notifier: any TransferNotifier = NoopTransferNotifier(),
        splashDuration: Duration = .zero
    ) {
        self.store = store
        self.biometrics = biometrics
        self.identity = identity
        self.permissions = permissions
        self.profile = profile
        self.kyc = kyc
        self.apple = apple
        self.sendDependencies = sendDependencies
        self.notifier = notifier
        send = SendViewModel(deps: sendDependencies, notifier: notifier)
        self.splashDuration = splashDuration
        onboarding = makeOnboarding()
        send.onRecipientsChanged = Self.indexRecipients
    }

    /// Spotlight and Siri's Send shortcut learn the saved recipients as they change.
    private static let indexRecipients: @MainActor ([Recipient]) -> Void = { RecipientSpotlight.shared.update($0) }

    /// The saved recipients for Siri and Spotlight. The system can launch the
    /// app only to ask this, before `start()` has run, so it reads the saved
    /// session itself; nothing is returned without one.
    func recipientsForSystem() async -> [Recipient] {
        guard session != nil || store.load() != nil else { return [] }
        await send.loadRecipientsIfNeeded()
        return send.state.recipients
    }

    /// True when a session exists, even before `start()` has run.
    func hasSessionForSystem() async -> Bool { session != nil || store.load() != nil }

    func start() async {
        guard phase == .launching else { return }
        // Deliberately no artificial delay: launch is as fast as the Keychain read.
        if splashDuration > .zero { try? await Task.sleep(for: splashDuration) }
        if let state = try? await sendDependencies.security.state() { frozen = state.frozen }
        if let saved = store.load() {
            session = saved
            phase = saved.biometricsEnabled ? .locked : .main
        } else {
            phase = .onboarding
            #if DEBUG
            let args = ProcessInfo.processInfo.arguments
            if let index = args.firstIndex(of: "-DEBUG_STEP"), args.indices.contains(index + 1) {
                let steps: [String: OnboardingState.Step] = [
                    "createPasscode": .createPasscode, "confirmPasscode": .confirmPasscode, "enterPasscode": .enterPasscode,
                    "phone": .phone, "code": .code, "personalDetails": .personalDetails, "kycIntro": .kycIntro,
                ]
                if let step = steps[args[index + 1]] { onboarding.debugJump(to: step) }
            }
            #endif
        }
    }

    func unlock(reason: String) async {
        guard phase == .locked else { return }
        switch await biometrics.authenticate(reason: reason) {
        case .success:
            unlockFailed = false
            phase = .main
        case .cancelled, .unavailable:
            unlockFailed = true
        }
    }

    /// Asks the person to confirm moving their own money, with Face ID or the
    /// device passcode, when they have turned that on. With it off there is
    /// nothing to ask, the same as the rest of the app.
    func confirmMoneyMove(reason: String) async -> Bool {
        guard session?.biometricsEnabled == true else { return true }
        return await biometrics.authenticate(reason: reason) == .success
    }

    func changeLanguage(_ new: AppLanguage) {
        if var current = session {
            current.languageRaw = new.rawValue
            session = current
            try? store.save(current)
        } else {
            onboarding.send(.selectLanguage(new))
        }
    }

    /// Turns Face ID on (asking the system first) or off. Returns whether the
    /// setting ended up on.
    @discardableResult
    func setBiometrics(_ enabled: Bool) async -> Bool {
        guard var current = session else { return false }
        if enabled, !(await permissions.requestBiometrics()) { return current.biometricsEnabled }
        current.biometricsEnabled = enabled
        session = current
        try? store.save(current)
        return enabled
    }

    func signOut() {
        store.clear()
        session = nil
        unlockFailed = false
        onboarding = makeOnboarding()
        send = SendViewModel(deps: sendDependencies, notifier: notifier)
        send.onRecipientsChanged = Self.indexRecipients
        RecipientSpotlight.shared.clear()
        pendingSiriRequest = nil
        phase = .onboarding
    }

    private func finishOnboarding(_ authSession: AuthSession, language chosen: AppLanguage, biometricsEnabled: Bool, verification: VerificationStatus) {
        let state = onboarding.state
        let name = state.draft
        let phone = state.phone.isEmpty ? nil : "+\(state.country.dialCode) \(state.phone)"
        let saved = StoredSession(
            userID: authSession.userID, languageRaw: chosen.rawValue, biometricsEnabled: biometricsEnabled, verification: verification,
            firstName: name.firstName.isEmpty ? nil : name.firstName, lastName: name.lastName.isEmpty ? nil : name.lastName, phone: phone
        )
        try? store.save(saved)
        session = saved
        phase = .main
    }

    /// The account-security service: freeze and trusted devices.
    var securityClient: any AccountSecurityClient { sendDependencies.security }

    /// The server owns the freeze; `frozen` only mirrors it, and only ever
    /// changes here. Persisted locally too — the simulated server
    /// "remembers" a freeze across launches, the way a real one would,
    /// since `SendDependencies.stubs()` re-seeds `AccountGate` from this
    /// same key at the next launch (see SendViewModel.swift).
    @discardableResult
    func setFrozen(_ on: Bool) async -> Bool {
        guard (try? await sendDependencies.security.setFrozen(on)) != nil else { return frozen }
        frozen = on
        UserDefaults.standard.set(on, forKey: "accountFrozen")
        return on
    }

    /// Re-checks the server directly rather than trusting the cached
    /// `frozen` — called right before a money-moving action gates on it, so
    /// a stale local copy can never block (or fail to block) a real send.
    /// Also self-heals `frozen` for anything else reading it.
    @discardableResult
    func refreshFrozen() async -> Bool {
        guard let state = try? await sendDependencies.security.state() else { return frozen }
        frozen = state.frozen
        return state.frozen
    }

    /// The identity service, for signed-in flows such as change passcode.
    var identityClient: any IdentityClient { identity }

    /// The identity-verification vendor boundary, for re-entering KYC from Settings (#21).
    var kycClient: any KycClient { kyc }

    func updateVerification(_ status: VerificationStatus) {
        guard var current = session else { return }
        current.verification = status
        session = current
        try? store.save(current)
    }

    func updateName(firstName: String, lastName: String) {
        guard var current = session else { return }
        current.firstName = firstName.isEmpty ? nil : firstName
        current.lastName = lastName.isEmpty ? nil : lastName
        session = current
        try? store.save(current)
    }

    private func makeOnboarding() -> OnboardingViewModel {
        OnboardingViewModel(identity: identity, permissions: permissions, profile: profile, kyc: kyc, apple: apple) { [weak self] session, language, biometrics, verification in
            self?.finishOnboarding(session, language: language, biometricsEnabled: biometrics, verification: verification)
        }
    }
}
