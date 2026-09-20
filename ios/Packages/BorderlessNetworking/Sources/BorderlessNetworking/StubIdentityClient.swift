import Foundation

/// In-memory stand-in for the identity service, used until the app talks
/// to the real backend. Accepts the code `123456`; rejects weak PINs the
/// way the server does. Never shipped in a release build's default path.
public struct StubIdentityClient: IdentityClient {
    public static let validCode = "123456"
    private let latency: Duration

    public init(latency: Duration = .milliseconds(400)) { self.latency = latency }

    public func requestOTP(identifier: String) async throws -> OTPChallenge {
        try await Task.sleep(for: latency)
        return OTPChallenge(requestID: UUID().uuidString, resendAfter: .seconds(60))
    }

    public func verifyOTP(requestID: String, code: String) async throws -> OTPVerification {
        try await Task.sleep(for: latency)
        guard code == Self.validCode else { throw IdentityError.invalidCode }
        return OTPVerification(preAuthToken: UUID().uuidString, isNewUser: true)
    }

    public func setPIN(preAuthToken: String, pin: String, language: AppLanguage) async throws -> AuthSession {
        try await Task.sleep(for: latency)
        guard PinPolicy.isAcceptable(pin) else { throw IdentityError.weakPIN }
        return AuthSession(userID: UUID().uuidString)
    }
}
