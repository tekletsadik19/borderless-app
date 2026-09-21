import BorderlessNetworking
import Foundation
import Observation

/// Owns the state and runs the reducer's effects. Views send actions;
/// they never mutate state directly.
@MainActor
@Observable
final class OnboardingViewModel {
    typealias Finish = @MainActor (AuthSession, AppLanguage, _ biometricsEnabled: Bool, _ verification: VerificationStatus) -> Void

    private(set) var state: OnboardingState
    private let identity: any IdentityClient
    private let permissions: any PermissionsClient
    private let profile: any ProfileClient
    private let kyc: any KycClient
    private let apple: any AppleAuthorizer
    private let now: @Sendable () -> Date
    private let onFinished: Finish

    init(
        identity: any IdentityClient,
        permissions: any PermissionsClient = GrantingPermissionsClient(),
        profile: any ProfileClient = StubProfileClient(latency: .zero),
        kyc: any KycClient = StubKycClient(latency: .zero),
        apple: any AppleAuthorizer = FakeAppleAuthorizer(),
        state: OnboardingState = OnboardingState(),
        now: @escaping @Sendable () -> Date = Date.init,
        onFinished: @escaping Finish = { _, _, _, _ in }
    ) {
        self.identity = identity
        self.permissions = permissions
        self.profile = profile
        self.kyc = kyc
        self.apple = apple
        self.state = state
        self.now = now
        self.onFinished = onFinished
    }

    #if DEBUG
    /// Design review only: jump straight to a step with plausible data.
    func debugJump(to step: OnboardingState.Step) {
        state.step = step
        state.preAuthToken = "debug"
        state.passcode = step == .confirmPasscode || step == .createPasscode ? "48" : ""
        state.confirmPasscode = step == .confirmPasscode ? "48" : ""
    }
    #endif

    func send(_ action: OnboardingAction) {
        guard let effect = OnboardingState.reduce(&state, action) else { return }
        Task { await run(effect) }
    }

    /// Runs the system Apple sheet and feeds the result in as an action.
    /// Cancelling the sheet is not an error, so it does nothing.
    func signInWithApple() {
        Task {
            do {
                let credential = try await apple.authorize()
                send(.appleAuthorized(identityToken: credential.identityToken, nonce: credential.nonce))
            } catch AppleAuthError.cancelled {
                return
            } catch {
                send(.appleFailed)
            }
        }
    }

    private func run(_ effect: OnboardingEffect) async {
        switch effect {
        case .requestOTP(let identifier):
            let result = await attempt(IdentityError.network) { try await self.identity.requestOTP(identifier: identifier) }
            send(.otpRequested(result, at: now()))
        case .verifyOTP(let requestID, let code):
            send(.otpVerified(await attempt(IdentityError.network) { try await self.identity.verifyOTP(requestID: requestID, code: code) }))
        case .setPasscode(let token, let passcode, let language):
            send(.accountCreated(await attempt(IdentityError.network) { try await self.identity.setPIN(preAuthToken: token, pin: passcode, language: language) }))
        case .logIn(let token, let passcode):
            send(.loggedIn(await attempt(IdentityError.network) { try await self.identity.loginPIN(preAuthToken: token, pin: passcode) }))
        case .verifyApple(let token, let nonce):
            send(.appleVerified(await attempt(IdentityError.network) { try await self.identity.verifyApple(identityToken: token, nonce: nonce) }))
        case .resetPasscode(let token, let passcode):
            send(.loggedIn(await attempt(IdentityError.network) { try await self.identity.resetPIN(preAuthToken: token, newPIN: passcode) }))
        case .saveDetails(let details):
            send(.detailsSaved(await attempt(ProfileError.network) { try await self.profile.save(details); return Ack.done }))
        case .startKyc(let document, let applicant):
            send(.kycStarted(await attempt(KycError.network) { try await self.kyc.start(document: document, applicant: applicant) }))
        case .uploadPhoto(let sessionID, let photo, let data):
            send(.photoUploaded(await attempt(KycError.network) { try await self.kyc.upload(sessionID: sessionID, photo: photo, jpeg: data); return Ack.done }))
        case .submitKyc(let sessionID):
            send(.kycFinished(await attempt(KycError.network) { try await self.kyc.submit(sessionID: sessionID) }))
        case .requestBiometrics:
            send(.biometricsResolved(await permissions.requestBiometrics()))
        case .requestNotifications:
            _ = await permissions.requestNotifications()
            send(.notificationsResolved)
        case .finish(let session, let language, let biometricsEnabled, let verification):
            onFinished(session, language, biometricsEnabled, verification)
        }
    }

    private func attempt<T: Sendable, E: Error & Sendable>(_ fallback: E, _ work: @Sendable () async throws -> T) async -> Result<T, E> {
        do { return .success(try await work()) } catch let error as E { return .failure(error) } catch { return .failure(fallback) }
    }
}
