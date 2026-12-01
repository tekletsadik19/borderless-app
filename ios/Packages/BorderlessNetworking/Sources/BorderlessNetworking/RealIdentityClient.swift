import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `identity.v1.IdentityService` through the Connect
/// protocol. Server refusals are deliberately coarse (the server never
/// says *why* a credential failed), so the mapping here is by call, not by
/// message text.
///
/// It also owns the session's tokens. Other clients ask `accessToken()`
/// for a bearer value; it refreshes ahead of expiry, and concurrent callers
/// share one refresh, because the server treats a replayed refresh token as
/// theft and ends the whole session.
public actor RealIdentityClient: IdentityClient {
    /// Raised by `accessToken()` when there is no usable session. The caller
    /// should send the user back through sign-in.
    public enum TokenError: Error, Equatable, Sendable { case signedOut }

    private nonisolated let api: any Borderless_Identity_V1_IdentityServiceClientInterface
    private let device: any DeviceIdentity
    private let vault: any RefreshTokenVault
    private let now: @Sendable () -> Date
    /// Refresh this long before the access token expires.
    private let leeway: TimeInterval = 30

    private var accessToken: String?
    private var accessExpiry = Date.distantPast
    private var refreshing: Task<String, Error>?

    public init(client: Connect.ProtocolClientInterface, device: any DeviceIdentity = KeychainDeviceIdentity(),
                vault: any RefreshTokenVault = KeychainRefreshTokenVault(), now: @escaping @Sendable () -> Date = Date.init) {
        self.api = Borderless_Identity_V1_IdentityServiceClient(client: client)
        self.device = device
        self.vault = vault
        self.now = now
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Identity_V1_IdentityServiceClientInterface, device: any DeviceIdentity,
                vault: any RefreshTokenVault, now: @escaping @Sendable () -> Date = Date.init) {
        self.api = interface
        self.device = device
        self.vault = vault
        self.now = now
    }

    // MARK: IdentityClient

    public func requestOTP(identifier: String) async throws -> OTPChallenge {
        var request = Borderless_Identity_V1_RequestOtpRequest()
        request.identifier = identifier
        let response = try Self.unwrap(await api.requestOtp(request: request, headers: [:]), unauthenticated: .invalidCode)
        return OTPChallenge(requestID: response.otpRequestID, resendAfter: .seconds(Int64(max(response.resendAfterSeconds, 1))))
    }

    public func verifyOTP(requestID: String, code: String) async throws -> OTPVerification {
        var request = Borderless_Identity_V1_VerifyOtpRequest()
        request.otpRequestID = requestID
        request.code = code
        let response = try Self.unwrap(await api.verifyOtp(request: request, headers: [:]), unauthenticated: .invalidCode)
        return OTPVerification(preAuthToken: response.preAuthToken, isNewUser: response.isNewUser)
    }

    public func verifyApple(identityToken: String, nonce: String) async throws -> OTPVerification {
        var request = Borderless_Identity_V1_VerifyAppleIdentityRequest()
        request.identityToken = identityToken
        request.nonce = nonce
        let response = try Self.unwrap(await api.verifyAppleIdentity(request: request, headers: [:]), unauthenticated: .invalidCode)
        return OTPVerification(preAuthToken: response.preAuthToken, isNewUser: response.isNewUser)
    }

    public func setPIN(preAuthToken: String, pin: String, language: AppLanguage) async throws -> AuthSession {
        var request = Borderless_Identity_V1_SetPinRequest()
        request.preAuthToken = preAuthToken
        request.pin = pin
        request.preferredLanguage = Borderless_Common_V1_Language(rawValue: Int(language.rawValue)) ?? .english
        request.deviceAttestation = try attestation()
        let response = try Self.unwrap(await api.setPin(request: request, headers: [:]), unauthenticated: .invalidCode, invalid: .weakPIN)
        return try adopt(response.session)
    }

    public func loginPIN(preAuthToken: String, pin: String) async throws -> AuthSession {
        var credential = Borderless_Identity_V1_PinCredential()
        credential.preAuthToken = preAuthToken
        credential.pin = pin
        var request = Borderless_Identity_V1_LoginRequest()
        request.pin = credential
        let response = try Self.unwrap(await api.login(request: request, headers: [:]), unauthenticated: .wrongPIN)
        return try adopt(response.session)
    }

    public func resetPIN(preAuthToken: String, newPIN: String) async throws -> AuthSession {
        var request = Borderless_Identity_V1_ResetPinRequest()
        request.preAuthToken = preAuthToken
        request.newPin = newPIN
        let response = try Self.unwrap(await api.resetPin(request: request, headers: [:]), unauthenticated: .invalidCode, invalid: .weakPIN)
        return try adopt(response.session)
    }

    public func changePasscode(current: String, new: String) async throws {
        var request = Borderless_Identity_V1_ChangePinRequest()
        request.currentPin = current
        request.newPin = new
        let response: Borderless_Identity_V1_ChangePinResponse
        do {
            let headers = try await bearerHeaders()
            response = try Self.unwrap(await api.changePin(request: request, headers: headers), unauthenticated: .network)
        } catch {
            throw ChangePasscodeError.network
        }
        switch response.status {
        case .changed: return
        case .wrongCurrentPin: throw ChangePasscodeError.wrongCurrent(attemptsLeft: Int(response.attemptsLeft))
        case .locked: throw ChangePasscodeError.lockedOut(retryAfter: .seconds(Int64(response.retryAfterSeconds)))
        case .weakNewPin: throw ChangePasscodeError.weakNew
        case .sameAsCurrent: throw ChangePasscodeError.sameAsCurrent
        case .unspecified, .UNRECOGNIZED: throw ChangePasscodeError.network
        }
    }

    // MARK: Session

    /// A bearer token for authenticated calls, refreshed if it is about to
    /// expire. Throws `TokenError.signedOut` when there is no session left.
    public func validAccessToken() async throws -> String {
        if let accessToken, accessExpiry.timeIntervalSince(now()) > leeway { return accessToken }
        if let refreshing { return try await refreshing.value }
        guard let refreshToken = vault.load() else { throw TokenError.signedOut }
        let task = Task { try await self.refresh(using: refreshToken) }
        refreshing = task
        defer { refreshing = nil }
        return try await task.value
    }

    /// Forgets the session on this device. Does not contact the server.
    public func signOut() {
        accessToken = nil
        accessExpiry = .distantPast
        vault.clear()
    }

    private func refresh(using refreshToken: String) async throws -> String {
        var request = Borderless_Identity_V1_RefreshTokenRequest()
        request.refreshToken = refreshToken
        let response = await api.refreshToken(request: request, headers: [:])
        if let error = response.error {
            // Only a definite refusal ends the session; a dropped connection must not.
            if error.code == .unauthenticated || error.code == .permissionDenied {
                signOut()
                throw TokenError.signedOut
            }
            throw IdentityError.network
        }
        guard let session = response.message?.session else { throw IdentityError.network }
        try adopt(session)
        return session.accessToken
    }

    private func bearerHeaders() async throws -> Connect.Headers {
        ["authorization": ["Bearer \(try await validAccessToken())"]]
    }

    @discardableResult
    private func adopt(_ session: Borderless_Identity_V1_AuthSession) throws -> AuthSession {
        guard !session.accessToken.isEmpty, !session.refreshToken.isEmpty else { throw IdentityError.network }
        try vault.save(session.refreshToken)
        accessToken = session.accessToken
        accessExpiry = now().addingTimeInterval(TimeInterval(session.accessTokenExpiresInSeconds))
        return AuthSession(userID: session.userID)
    }

    private func attestation() throws -> Borderless_Identity_V1_DeviceAttestation {
        let made = try SimulatedAttestation.make(device)
        var attestation = Borderless_Identity_V1_DeviceAttestation()
        attestation.platform = SimulatedAttestation.platform
        attestation.publicKey = made.publicKey
        attestation.attestationObject = made.object
        return attestation
    }

    // MARK: Errors

    /// `unauthenticated` is the server's single "that didn't check out", so
    /// each call says what it means there.
    private static func unwrap<T>(_ response: ResponseMessage<T>, unauthenticated: IdentityError, invalid: IdentityError = .network) throws -> T {
        if let error = response.error {
            switch error.code {
            case .unauthenticated, .permissionDenied: throw unauthenticated
            case .resourceExhausted: throw IdentityError.tooManyAttempts
            case .failedPrecondition: throw IdentityError.deviceAlreadyRegistered
            case .invalidArgument: throw invalid
            default: throw IdentityError.network
            }
        }
        guard let message = response.message else { throw IdentityError.network }
        return message
    }
}
