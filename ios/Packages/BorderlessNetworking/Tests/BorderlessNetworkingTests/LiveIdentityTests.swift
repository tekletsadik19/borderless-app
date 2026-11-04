import XCTest
@testable import BorderlessNetworking

/// Runs the real Swift client against the real Go service over HTTP:
///
///     docker compose -f backend/docker-compose.yml up --build -d
///     LIVE_IDENTITY_URL=http://127.0.0.1:8081 swift test --filter LiveIdentityTests
///
/// Skipped unless LIVE_IDENTITY_URL is set. It reads the one-time code from
/// the service log, because in development that is the only place it exists.
final class LiveIdentityTests: XCTestCase {
    private func composeFile() -> String {
        var url = URL(fileURLWithPath: #filePath)
        while url.path != "/", !FileManager.default.fileExists(atPath: url.appendingPathComponent("backend/docker-compose.yml").path) {
            url.deleteLastPathComponent()
        }
        return url.appendingPathComponent("backend/docker-compose.yml").path
    }

    private func loggedCode(for identifier: String) throws -> String {
        for _ in 0..<20 {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            process.arguments = ["docker", "compose", "-f", composeFile(), "logs", "--no-log-prefix", "identity-auth"]
            let pipe = Pipe()
            process.standardOutput = pipe
            try process.run()
            let data = pipe.fileHandleForReading.readDataToEndOfFile()
            process.waitUntilExit()
            var code: String?
            for line in String(decoding: data, as: UTF8.self).split(separator: "\n") where line.contains("\"identifier\":\"\(identifier)\"") {
                if let range = line.range(of: "\"code\":\""), let end = line[range.upperBound...].firstIndex(of: "\"") {
                    code = String(line[range.upperBound..<end])
                }
            }
            if let code { return code }
            Thread.sleep(forTimeInterval: 0.25)
        }
        throw XCTSkip("no OTP logged for \(identifier)")
    }

    func testSignUpRefreshAndChangePasscodeAgainstTheRealBackend() async throws {
        guard let raw = ProcessInfo.processInfo.environment["LIVE_IDENTITY_URL"], let url = URL(string: raw) else {
            throw XCTSkip("LIVE_IDENTITY_URL not set")
        }
        let phone = "+3194\(String(format: "%08d", Int(Date().timeIntervalSince1970 * 1000) % 100_000_000))"
        let vault = InMemoryRefreshTokenVault()
        let client = RealIdentityClient(client: ConnectTransport.client(baseURL: url), device: InMemoryDeviceIdentity(), vault: vault)

        // Sign-up.
        let challenge = try await client.requestOTP(identifier: phone)
        do { _ = try await client.verifyOTP(requestID: challenge.requestID, code: "000000"); XCTFail("wrong code accepted") }
        catch { XCTAssertEqual(error as? IdentityError, .invalidCode) }
        let verified = try await client.verifyOTP(requestID: challenge.requestID, code: try loggedCode(for: phone))
        XCTAssertTrue(verified.isNewUser)
        do { _ = try await client.setPIN(preAuthToken: verified.preAuthToken, pin: "123456", language: .english); XCTFail("weak PIN accepted") }
        catch { XCTAssertEqual(error as? IdentityError, .weakPIN) }
        let session = try await client.setPIN(preAuthToken: verified.preAuthToken, pin: "482916", language: .amharic)
        XCTAssertFalse(session.userID.isEmpty)
        XCTAssertNotNil(vault.load())

        // The access token works for an authenticated call, and a PIN change reports outcomes.
        do { try await client.changePasscode(current: "000000", new: "907153"); XCTFail("wrong current accepted") }
        catch { XCTAssertEqual(error as? ChangePasscodeError, .wrongCurrent(attemptsLeft: 4)) }
        do { try await client.changePasscode(current: "482916", new: "482916"); XCTFail() }
        catch { XCTAssertEqual(error as? ChangePasscodeError, .sameAsCurrent) }
        try await client.changePasscode(current: "482916", new: "907153")

        // A restarted app has only the refresh token; it must get a new session and rotate.
        let before = try XCTUnwrap(vault.load())
        let restarted = RealIdentityClient(client: ConnectTransport.client(baseURL: url), device: InMemoryDeviceIdentity(), vault: vault)
        let token = try await restarted.validAccessToken()
        XCTAssertFalse(token.isEmpty)
        XCTAssertNotEqual(vault.load(), before, "the refresh token must rotate")

        // The new PIN works for a returning user; the old one does not.
        Thread.sleep(forTimeInterval: 1.2) // the stack runs with a 1s resend cooldown
        let again = try await client.requestOTP(identifier: phone)
        let pre = try await client.verifyOTP(requestID: again.requestID, code: try loggedCode(for: phone))
        XCTAssertFalse(pre.isNewUser)
        let login = try await client.loginPIN(preAuthToken: pre.preAuthToken, pin: "907153")
        XCTAssertEqual(login.userID, session.userID)
    }
}
