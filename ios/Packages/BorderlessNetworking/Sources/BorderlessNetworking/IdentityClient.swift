import Foundation

/// Result of asking the server to send a one-time code.
public struct OTPChallenge: Equatable, Sendable {
    public let requestID: String
    public let resendAfter: Duration

    public init(requestID: String, resendAfter: Duration) {
        self.requestID = requestID
        self.resendAfter = resendAfter
    }
}

/// Proof that the OTP step succeeded; spent by `setPIN`.
public struct OTPVerification: Equatable, Sendable {
    public let preAuthToken: String
    public let isNewUser: Bool

    public init(preAuthToken: String, isNewUser: Bool) {
        self.preAuthToken = preAuthToken
        self.isNewUser = isNewUser
    }
}

public struct AuthSession: Equatable, Sendable {
    public let userID: String

    public init(userID: String) { self.userID = userID }
}

/// Failures the UI can act on. Deliberately coarse, mirroring the server,
/// which does not say why a credential was rejected.
public enum IdentityError: Error, Equatable, Sendable {
    case invalidCode
    case wrongPIN
    case weakPIN
    case tooManyAttempts
    /// This phone already belongs to another account.
    case deviceAlreadyRegistered
    case network
}

/// The onboarding surface of `borderless.identity.v1.IdentityService`.
/// Feature code depends on this protocol only, so screens can run against
/// `StubIdentityClient` until the generated Connect client is wired in.
public protocol IdentityClient: Sendable {
    func requestOTP(identifier: String) async throws -> OTPChallenge
    func verifyOTP(requestID: String, code: String) async throws -> OTPVerification
    /// New account: spends the pre-auth token to set the PIN and open a session.
    func setPIN(preAuthToken: String, pin: String, language: AppLanguage) async throws -> AuthSession
    /// Existing account on a new device: spends the pre-auth token to log in with the PIN.
    func loginPIN(preAuthToken: String, pin: String) async throws -> AuthSession
    /// Sign in with Apple: the alternative to the one-time code. Returns the
    /// same pre-auth token, so PIN creation and log-in work unchanged.
    /// `nonce` is the raw nonce whose SHA-256 the app gave Apple.
    func verifyApple(identityToken: String, nonce: String) async throws -> OTPVerification
    /// Forgot passcode: after re-verifying, sets a new PIN, ends all other
    /// sessions and opens a fresh one.
    func resetPIN(preAuthToken: String, newPIN: String) async throws -> AuthSession
    /// Signed-in change of passcode. The server verifies `current`; the app
    /// never stores either value. Does not end the current session.
    func changePasscode(current: String, new: String) async throws
}

/// What the change-passcode screen can act on.
public enum ChangePasscodeError: Error, Equatable, Sendable {
    /// The current passcode was wrong; `attemptsLeft` tries remain before lockout.
    case wrongCurrent(attemptsLeft: Int)
    /// Too many wrong attempts; try again after `retryAfter`.
    case lockedOut(retryAfter: Duration)
    /// The new passcode fails `PinPolicy`.
    case weakNew
    /// The new passcode equals the current one.
    case sameAsCurrent
    case network
}
