import XCTest
@testable import BorderlessNetworking

final class PinPolicyTests: XCTestCase {
    func testAcceptsReasonablePINs() {
        for pin in ["482915", "907153", "135790"] { XCTAssertTrue(PinPolicy.isAcceptable(pin), pin) }
    }

    func testRejectsWeakAndMalformedPINs() {
        for pin in ["111111", "123456", "654321", "012345", "98765", "1234567", "12a456", "", "٤٨٢٩١٥"] {
            XCTAssertFalse(PinPolicy.isAcceptable(pin), pin)
        }
    }

    func testStubRejectsWrongCodeAndWeakPIN() async throws {
        let client = StubIdentityClient(latency: .zero)
        let challenge = try await client.requestOTP(identifier: "+31612345678")
        do {
            _ = try await client.verifyOTP(requestID: challenge.requestID, code: "000000")
            XCTFail("wrong code must fail")
        } catch { XCTAssertEqual(error as? IdentityError, .invalidCode) }
        let verified = try await client.verifyOTP(requestID: challenge.requestID, code: StubIdentityClient.validCode)
        XCTAssertTrue(verified.isNewUser)
        do {
            _ = try await client.setPIN(preAuthToken: verified.preAuthToken, pin: "111111", language: .english)
            XCTFail("weak PIN must fail")
        } catch { XCTAssertEqual(error as? IdentityError, .weakPIN) }
    }

    func testReturningUserMustLogInWithTheirPIN() async throws {
        let client = StubIdentityClient(latency: .zero)
        func verify() async throws -> OTPVerification {
            let c = try await client.requestOTP(identifier: "+31600000000")
            return try await client.verifyOTP(requestID: c.requestID, code: StubIdentityClient.validCode)
        }
        let first = try await verify()
        let created = try await client.setPIN(preAuthToken: first.preAuthToken, pin: "482915", language: .amharic)

        let second = try await verify()
        XCTAssertFalse(second.isNewUser)
        do {
            _ = try await client.loginPIN(preAuthToken: second.preAuthToken, pin: "000000")
            XCTFail("wrong PIN must fail")
        } catch { XCTAssertEqual(error as? IdentityError, .wrongPIN) }
        let session = try await client.loginPIN(preAuthToken: second.preAuthToken, pin: "482915")
        XCTAssertEqual(session.userID, created.userID)
    }

    func testFiveWrongPINsLockTheAccount() async throws {
        let client = StubIdentityClient(latency: .zero)
        let c = try await client.requestOTP(identifier: "+31611111111")
        let v = try await client.verifyOTP(requestID: c.requestID, code: StubIdentityClient.validCode)
        _ = try await client.setPIN(preAuthToken: v.preAuthToken, pin: "482915", language: .english)
        let c2 = try await client.requestOTP(identifier: "+31611111111")
        let v2 = try await client.verifyOTP(requestID: c2.requestID, code: StubIdentityClient.validCode)
        var last: IdentityError?
        for _ in 0..<5 {
            do { _ = try await client.loginPIN(preAuthToken: v2.preAuthToken, pin: "000000") } catch { last = error as? IdentityError }
        }
        XCTAssertEqual(last, .tooManyAttempts)
        do {
            _ = try await client.loginPIN(preAuthToken: v2.preAuthToken, pin: "482915")
            XCTFail("locked account must refuse even the right PIN")
        } catch { XCTAssertEqual(error as? IdentityError, .tooManyAttempts) }
    }

    func testLanguageWireValuesMatchProto() {
        XCTAssertEqual(AppLanguage.allCases.map(\.rawValue), [1, 2, 3, 4])
    }
}
