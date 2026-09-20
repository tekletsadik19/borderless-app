import BorderlessNetworking
import Observation

/// Top-level app state: which of the four startup phases is showing.
/// Launching -> (no session) onboarding | (session) locked -> main.
@MainActor
@Observable
final class AppModel {
    enum Phase: Equatable { case launching, onboarding, locked, main }

    private(set) var phase: Phase = .launching
    private(set) var language: AppLanguage?
    private(set) var session: StoredSession?
    private(set) var onboarding: OnboardingViewModel!
    private(set) var unlockFailed = false

    private let store: any SessionStore
    private let biometrics: any BiometricAuthenticator
    private let identity: any IdentityClient
    private let splashDuration: Duration

    init(
        store: any SessionStore,
        biometrics: any BiometricAuthenticator,
        identity: any IdentityClient,
        splashDuration: Duration = .milliseconds(900)
    ) {
        self.store = store
        self.biometrics = biometrics
        self.identity = identity
        self.splashDuration = splashDuration
        onboarding = makeOnboarding()
    }

    func start() async {
        guard phase == .launching else { return }
        try? await Task.sleep(for: splashDuration)
        if let saved = store.load() {
            session = saved
            language = saved.language
            phase = .locked
        } else {
            phase = .onboarding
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

    func changeLanguage(_ new: AppLanguage) {
        language = new
        if var current = session {
            current.languageRaw = new.rawValue
            session = current
            try? store.save(current)
        }
    }

    func signOut() {
        store.clear()
        session = nil
        language = nil
        unlockFailed = false
        onboarding = makeOnboarding()
        phase = .onboarding
    }

    private func finishOnboarding(_ authSession: AuthSession, language chosen: AppLanguage) {
        let saved = StoredSession(userID: authSession.userID, languageRaw: chosen.rawValue)
        try? store.save(saved)
        session = saved
        language = chosen
        phase = .main
    }

    private func makeOnboarding() -> OnboardingViewModel {
        OnboardingViewModel(identity: identity) { [weak self] session, language in
            self?.finishOnboarding(session, language: language)
        }
    }
}
