import Foundation

/// In-memory stand-in for the identity service, used until the app talks
/// to the real backend. It behaves like the real one where the UI cares:
/// any phone accepts the code `123456`, a number that already finished
/// onboarding is a returning user who must enter their passcode, weak
/// PINs are rejected, and five wrong passcodes lock the account.
public actor StubIdentityClient: IdentityClient {
    public static let validCode = "123456"
    private static let maxPinAttempts = 5
    /// Passcode of the seeded demo session used by the change-passcode flow.
    public static let demoPasscode = "135790"
    public static let lockoutDuration: Duration = .seconds(15 * 60)

    private struct Account { var pin: String; var userID: String; var failures = 0 }

    private let latency: Duration
    private var identifierByRequest: [String: String] = [:]
    private var identifierByPreAuth: [String: String] = [:]
    private var accounts: [String: Account] = [:]
    private var activeIdentifier: String?
    private var demoAccount = Account(pin: StubIdentityClient.demoPasscode, userID: "demo")

    public init(latency: Duration = .milliseconds(400)) { self.latency = latency }

    public func requestOTP(identifier: String) async throws -> OTPChallenge {
        try await Task.sleep(for: latency)
        let id = UUID().uuidString
        identifierByRequest[id] = identifier
        return OTPChallenge(requestID: id, resendAfter: .seconds(45))
    }

    public func verifyOTP(requestID: String, code: String) async throws -> OTPVerification {
        try await Task.sleep(for: latency)
        guard code == Self.validCode, let identifier = identifierByRequest[requestID] else { throw IdentityError.invalidCode }
        let token = UUID().uuidString
        identifierByPreAuth[token] = identifier
        return OTPVerification(preAuthToken: token, isNewUser: accounts[identifier] == nil)
    }

    public func setPIN(preAuthToken: String, pin: String, language: AppLanguage) async throws -> AuthSession {
        try await Task.sleep(for: latency)
        guard let identifier = identifierByPreAuth.removeValue(forKey: preAuthToken) else { throw IdentityError.invalidCode }
        guard PinPolicy.isAcceptable(pin) else {
            identifierByPreAuth[preAuthToken] = identifier
            throw IdentityError.weakPIN
        }
        let account = Account(pin: pin, userID: UUID().uuidString)
        accounts[identifier] = account
        activeIdentifier = identifier
        return AuthSession(userID: account.userID)
    }

    public func verifyApple(identityToken: String, nonce: String) async throws -> OTPVerification {
        try await Task.sleep(for: latency)
        guard !identityToken.isEmpty, !nonce.isEmpty else { throw IdentityError.invalidCode }
        // A stable per-token identity, like Apple's per-app subject.
        let identifier = "apple:" + identityToken
        let token = UUID().uuidString
        identifierByPreAuth[token] = identifier
        return OTPVerification(preAuthToken: token, isNewUser: accounts[identifier] == nil)
    }

    public func resetPIN(preAuthToken: String, newPIN: String) async throws -> AuthSession {
        try await Task.sleep(for: latency)
        guard let identifier = identifierByPreAuth[preAuthToken], var account = accounts[identifier] else {
            throw IdentityError.invalidCode
        }
        guard PinPolicy.isAcceptable(newPIN) else { throw IdentityError.weakPIN }
        identifierByPreAuth[preAuthToken] = nil
        account.pin = newPIN
        account.failures = 0
        accounts[identifier] = account
        activeIdentifier = identifier
        return AuthSession(userID: account.userID)
    }

    public func loginPIN(preAuthToken: String, pin: String) async throws -> AuthSession {
        try await Task.sleep(for: latency)
        guard let identifier = identifierByPreAuth[preAuthToken], var account = accounts[identifier] else {
            throw IdentityError.invalidCode
        }
        if account.failures >= Self.maxPinAttempts { throw IdentityError.tooManyAttempts }
        guard account.pin == pin else {
            account.failures += 1
            accounts[identifier] = account
            throw account.failures >= Self.maxPinAttempts ? IdentityError.tooManyAttempts : IdentityError.wrongPIN
        }
        identifierByPreAuth[preAuthToken] = nil
        account.failures = 0
        accounts[identifier] = account
        activeIdentifier = identifier
        return AuthSession(userID: account.userID)
    }

    /// Simulated server-side check; the passcode lives only in this actor.
    /// Signed-in accounts from this run are used; otherwise the demo account.
    public func changePasscode(current: String, new: String) async throws {
        try await Task.sleep(for: latency)
        var account = activeIdentifier.flatMap { accounts[$0] } ?? demoAccount
        func save() { if let id = activeIdentifier, accounts[id] != nil { accounts[id] = account } else { demoAccount = account } }
        if account.failures >= Self.maxPinAttempts { throw ChangePasscodeError.lockedOut(retryAfter: Self.lockoutDuration) }
        guard account.pin == current else {
            account.failures += 1
            save()
            if account.failures >= Self.maxPinAttempts { throw ChangePasscodeError.lockedOut(retryAfter: Self.lockoutDuration) }
            throw ChangePasscodeError.wrongCurrent(attemptsLeft: Self.maxPinAttempts - account.failures)
        }
        guard PinPolicy.isAcceptable(new) else { throw ChangePasscodeError.weakNew }
        guard new != current else { throw ChangePasscodeError.sameAsCurrent }
        account.pin = new
        account.failures = 0
        save()
    }
}
