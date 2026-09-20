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
        do {
            _ = try await client.setPIN(preAuthToken: verified.preAuthToken, pin: "111111", language: .english)
            XCTFail("weak PIN must fail")
        } catch { XCTAssertEqual(error as? IdentityError, .weakPIN) }
    }

    func testLanguageWireValuesMatchProto() {
        XCTAssertEqual(AppLanguage.allCases.map(\.rawValue), [1, 2, 3, 4])
    }
}
