import BorderlessAPI
import Connect
import CryptoKit
import XCTest
@testable import BorderlessNetworking

final class RealIdentityClientTests: XCTestCase {
    private typealias Api = Borderless_Identity_V1_IdentityServiceClientInterface

    /// A canned service that records what it was sent. Anything the tests
    /// don't script answers `unimplemented`, so a stray call fails loudly.
    private final class Fake: Api, @unchecked Sendable {
        var errors: [String: ConnectError] = [:]
        var session = Borderless_Identity_V1_AuthSession()
        var verify = Borderless_Identity_V1_VerifyOtpResponse()
        var changePin = Borderless_Identity_V1_ChangePinResponse()
        var otp = Borderless_Identity_V1_RequestOtpResponse()
        private(set) var setPin: Borderless_Identity_V1_SetPinRequest?
        private(set) var login: Borderless_Identity_V1_LoginRequest?
        private(set) var refreshTokens: [String] = []
        private(set) var changeHeaders: Connect.Headers = [:]
        var refreshDelay: Duration = .zero

        private func reply<T: ProtobufMessage>(_ name: String, _ message: T) -> ResponseMessage<T> {
            if let error = errors[name] { return ResponseMessage(code: error.code, result: .failure(error)) }
            return ResponseMessage(result: .success(message))
        }
        private func none<T: ProtobufMessage>(_: T.Type) -> ResponseMessage<T> {
            let error = ConnectError(code: .unimplemented, message: "not scripted")
            return ResponseMessage(code: .unimplemented, result: .failure(error))
        }

        func requestOtp(request: Borderless_Identity_V1_RequestOtpRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_RequestOtpResponse> { reply("requestOtp", otp) }
        func verifyOtp(request: Borderless_Identity_V1_VerifyOtpRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_VerifyOtpResponse> { reply("verifyOtp", verify) }
        func verifyAppleIdentity(request: Borderless_Identity_V1_VerifyAppleIdentityRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_VerifyAppleIdentityResponse> { none(Borderless_Identity_V1_VerifyAppleIdentityResponse.self) }
        func resetPin(request: Borderless_Identity_V1_ResetPinRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_ResetPinResponse> {
            var r = Borderless_Identity_V1_ResetPinResponse(); r.session = session; return reply("resetPin", r)
        }
        func setPin(request: Borderless_Identity_V1_SetPinRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_SetPinResponse> {
            setPin = request
            var r = Borderless_Identity_V1_SetPinResponse(); r.session = session; return reply("setPin", r)
        }
        func login(request: Borderless_Identity_V1_LoginRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_LoginResponse> {
            login = request
            var r = Borderless_Identity_V1_LoginResponse(); r.session = session; return reply("login", r)
        }
        func changePin(request: Borderless_Identity_V1_ChangePinRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_ChangePinResponse> {
            changeHeaders = headers
            return reply("changePin", changePin)
        }
        func createLoginChallenge(request: Borderless_Identity_V1_CreateLoginChallengeRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_CreateLoginChallengeResponse> { none(Borderless_Identity_V1_CreateLoginChallengeResponse.self) }
        func refreshToken(request: Borderless_Identity_V1_RefreshTokenRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_RefreshTokenResponse> {
            refreshTokens.append(request.refreshToken)
            try? await Task.sleep(for: refreshDelay)
            var next = Borderless_Identity_V1_AuthSession()
            next.userID = "u-1"; next.accessToken = "access-\(refreshTokens.count)"; next.refreshToken = "refresh-\(refreshTokens.count)"
            next.accessTokenExpiresInSeconds = 600
            var r = Borderless_Identity_V1_RefreshTokenResponse(); r.session = next
            return reply("refreshToken", r)
        }
        func registerDevice(request: Borderless_Identity_V1_RegisterDeviceRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_RegisterDeviceResponse> { none(Borderless_Identity_V1_RegisterDeviceResponse.self) }
        func listDevices(request: Borderless_Identity_V1_ListDevicesRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_ListDevicesResponse> { none(Borderless_Identity_V1_ListDevicesResponse.self) }
        func revokeDevice(request: Borderless_Identity_V1_RevokeDeviceRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_RevokeDeviceResponse> { none(Borderless_Identity_V1_RevokeDeviceResponse.self) }
        func freezeAccount(request: Borderless_Identity_V1_FreezeAccountRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Identity_V1_FreezeAccountResponse> { none(Borderless_Identity_V1_FreezeAccountResponse.self) }
    }

    private final class Clock: @unchecked Sendable {
        var now = Date(timeIntervalSince1970: 1_800_000_000)
    }

    private func signedIn(access: String = "access-0", refresh: String = "refresh-0", expires: Int32 = 600) -> Borderless_Identity_V1_AuthSession {
        var s = Borderless_Identity_V1_AuthSession()
        s.userID = "u-1"; s.accessToken = access; s.refreshToken = refresh; s.accessTokenExpiresInSeconds = expires
        return s
    }

    private func make(_ fake: Fake, vault: InMemoryRefreshTokenVault = InMemoryRefreshTokenVault(), clock: Clock = Clock(),
                      device: InMemoryDeviceIdentity = InMemoryDeviceIdentity()) -> RealIdentityClient {
        RealIdentityClient(interface: fake, device: device, vault: vault, now: { clock.now })
    }

    // MARK: Onboarding

    func testSetPINSendsAValidSimulatedAttestationAndKeepsOnlyTheRefreshToken() async throws {
        let fake = Fake(); fake.session = signedIn()
        let vault = InMemoryRefreshTokenVault()
        let device = InMemoryDeviceIdentity()
        let session = try await make(fake, vault: vault, device: device).setPIN(preAuthToken: "pre", pin: "482916", language: .amharic)

        XCTAssertEqual(session, AuthSession(userID: "u-1"))
        XCTAssertEqual(vault.load(), "refresh-0")
        let sent = try XCTUnwrap(fake.setPin)
        XCTAssertEqual(sent.preAuthToken, "pre")
        XCTAssertEqual(sent.preferredLanguage, .amharic)
        let att = sent.deviceAttestation
        XCTAssertEqual(att.platform, "IOS_APP_ATTEST")
        // Exactly what the Go SimulatedVerifier checks.
        let key = try Curve25519.Signing.PublicKey(rawRepresentation: try XCTUnwrap(Data(base64Encoded: att.publicKey)))
        let statement = Data(SHA256.hash(data: Data("borderless-dev-attestation-v1:IOS_APP_ATTEST:\(att.publicKey)".utf8)))
        XCTAssertTrue(key.isValidSignature(att.attestationObject, for: statement))
        XCTAssertEqual(key.rawRepresentation, try device.publicKey())
    }

    func testAnIncompleteSessionIsNotAdopted() async {
        let fake = Fake(); fake.session = signedIn(refresh: "")
        let vault = InMemoryRefreshTokenVault()
        do {
            _ = try await make(fake, vault: vault).setPIN(preAuthToken: "p", pin: "482916", language: .english)
            XCTFail("expected a failure")
        } catch { XCTAssertEqual(error as? IdentityError, .network) }
        XCTAssertNil(vault.load())
    }

    func testErrorsMapByCallBecauseTheServerIsCoarse() async throws {
        let fake = Fake()
        let client = make(fake)
        func expect(_ name: String, _ code: Code, _ want: IdentityError, _ run: () async throws -> Void) async {
            fake.errors = [name: ConnectError(code: code, message: "x", exception: nil, details: [], metadata: [:])]
            do { try await run(); XCTFail("\(name) should throw") } catch { XCTAssertEqual(error as? IdentityError, want, name) }
        }
        await expect("verifyOtp", .unauthenticated, .invalidCode) { _ = try await client.verifyOTP(requestID: "r", code: "1") }
        await expect("login", .unauthenticated, .wrongPIN) { _ = try await client.loginPIN(preAuthToken: "p", pin: "1") }
        await expect("login", .resourceExhausted, .tooManyAttempts) { _ = try await client.loginPIN(preAuthToken: "p", pin: "1") }
        await expect("requestOtp", .resourceExhausted, .tooManyAttempts) { _ = try await client.requestOTP(identifier: "+31") }
        await expect("setPin", .invalidArgument, .weakPIN) { _ = try await client.setPIN(preAuthToken: "p", pin: "123456", language: .english) }
        await expect("setPin", .failedPrecondition, .deviceAlreadyRegistered) { _ = try await client.setPIN(preAuthToken: "p", pin: "739184", language: .english) }
        await expect("resetPin", .invalidArgument, .weakPIN) { _ = try await client.resetPIN(preAuthToken: "p", newPIN: "123456") }
        await expect("requestOtp", .invalidArgument, .network) { _ = try await client.requestOTP(identifier: "") }
        await expect("verifyOtp", .unavailable, .network) { _ = try await client.verifyOTP(requestID: "r", code: "1") }
    }

    func testVerifyOTPMapsTheResponse() async throws {
        let fake = Fake(); fake.verify.preAuthToken = "tok"; fake.verify.isNewUser = true; fake.otp.otpRequestID = "r-9"; fake.otp.resendAfterSeconds = 60
        let client = make(fake)
        let challenge = try await client.requestOTP(identifier: "+31600000000")
        XCTAssertEqual(challenge, OTPChallenge(requestID: "r-9", resendAfter: .seconds(60)))
        let verified = try await client.verifyOTP(requestID: "r-9", code: "123456")
        XCTAssertEqual(verified, OTPVerification(preAuthToken: "tok", isNewUser: true))
    }

    // MARK: Tokens

    func testAccessTokenIsReusedUntilItIsAboutToExpireThenRefreshedAndRotated() async throws {
        let fake = Fake(); fake.session = signedIn(expires: 600)
        let vault = InMemoryRefreshTokenVault(), clock = Clock()
        let client = make(fake, vault: vault, clock: clock)
        _ = try await client.loginPIN(preAuthToken: "p", pin: "482916")

        let first = try await client.validAccessToken()
        XCTAssertEqual(first, "access-0")
        XCTAssertTrue(fake.refreshTokens.isEmpty)

        clock.now.addTimeInterval(580) // inside the 30s leeway
        let second = try await client.validAccessToken()
        XCTAssertEqual(second, "access-1")
        XCTAssertEqual(fake.refreshTokens, ["refresh-0"])
        XCTAssertEqual(vault.load(), "refresh-1", "the rotated refresh token must be saved before it is needed again")
    }

    func testConcurrentCallersShareOneRefresh() async throws {
        // Two refreshes with the same token would look like theft to the server.
        let fake = Fake(); fake.refreshDelay = .milliseconds(100)
        let client = make(fake, vault: InMemoryRefreshTokenVault(token: "refresh-0"))
        let tokens = try await withThrowingTaskGroup(of: String.self) { group in
            for _ in 0..<5 { group.addTask { try await client.validAccessToken() } }
            return try await group.reduce(into: []) { $0.append($1) }
        }
        XCTAssertEqual(Set(tokens), ["access-1"])
        XCTAssertEqual(fake.refreshTokens, ["refresh-0"])
    }

    func testNoSessionMeansSignedOut() async {
        do { _ = try await make(Fake()).validAccessToken(); XCTFail() }
        catch { XCTAssertEqual(error as? RealIdentityClient.TokenError, .signedOut) }
    }

    func testRefusedRefreshEndsTheSessionButADroppedConnectionDoesNot() async throws {
        let fake = Fake()
        let vault = InMemoryRefreshTokenVault(token: "refresh-0")
        let client = make(fake, vault: vault)

        fake.errors = ["refreshToken": ConnectError(code: .unavailable, message: "offline", exception: nil, details: [], metadata: [:])]
        do { _ = try await client.validAccessToken(); XCTFail() } catch { XCTAssertEqual(error as? IdentityError, .network) }
        XCTAssertEqual(vault.load(), "refresh-0", "going offline must not sign the user out")

        fake.errors = ["refreshToken": ConnectError(code: .unauthenticated, message: "no", exception: nil, details: [], metadata: [:])]
        do { _ = try await client.validAccessToken(); XCTFail() } catch { XCTAssertEqual(error as? RealIdentityClient.TokenError, .signedOut) }
        XCTAssertNil(vault.load())
    }

    func testSignOutForgetsTheSession() async throws {
        let fake = Fake(); fake.session = signedIn()
        let vault = InMemoryRefreshTokenVault()
        let client = make(fake, vault: vault)
        _ = try await client.loginPIN(preAuthToken: "p", pin: "482916")
        await client.signOut()
        XCTAssertNil(vault.load())
        do { _ = try await client.validAccessToken(); XCTFail() } catch { XCTAssertEqual(error as? RealIdentityClient.TokenError, .signedOut) }
    }

    // MARK: Change passcode

    func testChangePasscodeSendsTheBearerTokenAndMapsEveryOutcome() async throws {
        let fake = Fake(); fake.session = signedIn(access: "tok")
        let client = make(fake)
        _ = try await client.loginPIN(preAuthToken: "p", pin: "482916")

        fake.changePin.status = .changed
        try await client.changePasscode(current: "482916", new: "907153")
        XCTAssertEqual(fake.changeHeaders["authorization"], ["Bearer tok"])

        func expect(_ status: Borderless_Identity_V1_ChangePinStatus, _ want: ChangePasscodeError, left: Int32 = 0, retry: Int32 = 0) async {
            fake.changePin.status = status; fake.changePin.attemptsLeft = left; fake.changePin.retryAfterSeconds = retry
            do { try await client.changePasscode(current: "a", new: "b"); XCTFail("\(status)") } catch { XCTAssertEqual(error as? ChangePasscodeError, want) }
        }
        await expect(.wrongCurrentPin, .wrongCurrent(attemptsLeft: 3), left: 3)
        await expect(.locked, .lockedOut(retryAfter: .seconds(900)), retry: 900)
        await expect(.weakNewPin, .weakNew)
        await expect(.sameAsCurrent, .sameAsCurrent)
        await expect(.unspecified, .network)
    }

    func testChangePasscodeWithoutASessionIsANetworkFailureNotACrash() async {
        do { try await make(Fake()).changePasscode(current: "a", new: "b"); XCTFail() }
        catch { XCTAssertEqual(error as? ChangePasscodeError, .network) }
    }
}
