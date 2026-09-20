import BorderlessNetworking
import Observation

/// Owns the state and runs the reducer's effects. Views send actions;
/// they never mutate state directly.
@MainActor
@Observable
final class OnboardingViewModel {
    private(set) var state: OnboardingState
    private let identity: any IdentityClient
    private let onFinished: @MainActor (AuthSession, AppLanguage) -> Void

    init(
        identity: any IdentityClient,
        state: OnboardingState = OnboardingState(),
        onFinished: @escaping @MainActor (AuthSession, AppLanguage) -> Void = { _, _ in }
    ) {
        self.identity = identity
        self.state = state
        self.onFinished = onFinished
    }

    func send(_ action: OnboardingAction) {
        let effect = OnboardingState.reduce(&state, action)
        if case .pinSet(.success(let session)) = action, let language = state.language {
            // Let the "all set" screen register before handing over to the app.
            Task {
                try? await Task.sleep(for: .milliseconds(1100))
                onFinished(session, language)
            }
        }
        if let effect { Task { await run(effect) } }
    }

    private func run(_ effect: OnboardingEffect) async {
        switch effect {
        case .requestOTP(let identifier):
            send(.otpRequested(await result { try await self.identity.requestOTP(identifier: identifier) }))
        case .verifyOTP(let requestID, let code):
            send(.otpVerified(await result { try await self.identity.verifyOTP(requestID: requestID, code: code) }))
        case .setPIN(let token, let pin, let language):
            send(.pinSet(await result { try await self.identity.setPIN(preAuthToken: token, pin: pin, language: language) }))
        }
    }

    private func result<T: Sendable>(_ work: @Sendable () async throws -> T) async -> Result<T, IdentityError> {
        do { return .success(try await work()) } catch let error as IdentityError { return .failure(error) } catch { return .failure(.network) }
    }
}
