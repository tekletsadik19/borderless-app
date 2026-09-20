import BorderlessNetworking
import Foundation
import Observation

/// Owns the state and runs the reducer's effects. Views send actions;
/// they never mutate state directly.
@MainActor
@Observable
final class OnboardingViewModel {
    typealias Finish = @MainActor (AuthSession, AppLanguage, _ biometricsEnabled: Bool) -> Void

    private(set) var state: OnboardingState
    private let identity: any IdentityClient
    private let permissions: any PermissionsClient
    private let now: @Sendable () -> Date
    private let onFinished: Finish

    init(
        identity: any IdentityClient,
        permissions: any PermissionsClient = GrantingPermissionsClient(),
        state: OnboardingState = OnboardingState(),
        now: @escaping @Sendable () -> Date = Date.init,
        onFinished: @escaping Finish = { _, _, _ in }
    ) {
        self.identity = identity
        self.permissions = permissions
        self.state = state
        self.now = now
        self.onFinished = onFinished
    }

    func send(_ action: OnboardingAction) {
        guard let effect = OnboardingState.reduce(&state, action) else { return }
        Task { await run(effect) }
    }

    private func run(_ effect: OnboardingEffect) async {
        switch effect {
        case .requestOTP(let identifier):
            let result = await attempt { try await self.identity.requestOTP(identifier: identifier) }
            send(.otpRequested(result, at: now()))
        case .verifyOTP(let requestID, let code):
            send(.otpVerified(await attempt { try await self.identity.verifyOTP(requestID: requestID, code: code) }))
        case .setPasscode(let token, let passcode, let language):
            send(.accountCreated(await attempt { try await self.identity.setPIN(preAuthToken: token, pin: passcode, language: language) }))
        case .logIn(let token, let passcode):
            send(.loggedIn(await attempt { try await self.identity.loginPIN(preAuthToken: token, pin: passcode) }))
        case .requestBiometrics:
            send(.biometricsResolved(await permissions.requestBiometrics()))
        case .requestNotifications:
            _ = await permissions.requestNotifications()
            send(.notificationsResolved)
        case .finish(let session, let language, let biometricsEnabled):
            onFinished(session, language, biometricsEnabled)
        }
    }

    private func attempt<T: Sendable>(_ work: @Sendable () async throws -> T) async -> Result<T, IdentityError> {
        do { return .success(try await work()) } catch let error as IdentityError { return .failure(error) } catch { return .failure(.network) }
    }
}
