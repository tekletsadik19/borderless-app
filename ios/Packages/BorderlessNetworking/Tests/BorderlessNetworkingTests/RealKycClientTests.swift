import BorderlessAPI
import Connect
import XCTest
@testable import BorderlessNetworking

final class RealKycClientTests: XCTestCase {
    /// A canned service: returns what it is told, records requests and headers.
    private final class FakeService: Borderless_Kyc_V1_KycServiceClientInterface, @unchecked Sendable {
        var start = Borderless_Kyc_V1_StartVerificationResponse()
        var submit = Borderless_Kyc_V1_SubmitVerificationResponse()
        var status = Borderless_Kyc_V1_GetVerificationStatusResponse()
        var error: ConnectError?
        private(set) var lastStart: Borderless_Kyc_V1_StartVerificationRequest?
        private(set) var lastUpload: Borderless_Kyc_V1_UploadDocumentRequest?
        private(set) var lastSubmit: Borderless_Kyc_V1_SubmitVerificationRequest?
        private(set) var lastHeaders: Connect.Headers = [:]

        private func reply<T: ProtobufMessage>(_ message: T, _ headers: Connect.Headers) -> ResponseMessage<T> {
            lastHeaders = headers
            if let error { return ResponseMessage(code: error.code, result: .failure(error)) }
            return ResponseMessage(result: .success(message))
        }

        func startVerification(request: Borderless_Kyc_V1_StartVerificationRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Kyc_V1_StartVerificationResponse> { lastStart = request; return reply(start, headers) }
        func uploadDocument(request: Borderless_Kyc_V1_UploadDocumentRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Kyc_V1_UploadDocumentResponse> { lastUpload = request; return reply(.init(), headers) }
        func submitVerification(request: Borderless_Kyc_V1_SubmitVerificationRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Kyc_V1_SubmitVerificationResponse> { lastSubmit = request; return reply(submit, headers) }
        func getVerificationStatus(request: Borderless_Kyc_V1_GetVerificationStatusRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Kyc_V1_GetVerificationStatusResponse> { reply(status, headers) }
    }

    private let applicant = PersonalDetails(firstName: "Selam", lastName: "Tesfaye", birthDay: 2, birthMonth: 4, birthYear: 1990, countryCode: "NL")

    private func status(_ state: Borderless_Kyc_V1_VerificationState, simulated: Bool = false) -> Borderless_Kyc_V1_VerificationStatus {
        var s = Borderless_Kyc_V1_VerificationStatus()
        s.state = state
        s.simulated = simulated
        return s
    }

    func testStartSendsTheApplicantAndKeepsTheSDKToken() async throws {
        let service = FakeService()
        service.start.verificationID = "v1"
        service.start.sdkAccessToken = "_act-sbx-1"
        service.start.sdkTokenExpiresAtUnix = 1_900_000_000
        service.start.status = status(.pending, simulated: true)
        let client = RealKycClient(interface: service, token: { "tok" })

        let id = try await client.start(document: .residencePermit, applicant: applicant)
        XCTAssertEqual(id, "v1")
        let session = await client.session
        XCTAssertEqual(session, KycSession(id: "v1", sdkAccessToken: "_act-sbx-1", sdkTokenExpiresAt: Date(timeIntervalSince1970: 1_900_000_000), simulated: true))
        XCTAssertEqual(service.lastStart?.documentType, .residencePermit)
        XCTAssertEqual(service.lastStart?.applicant.lastName, "Tesfaye")
        XCTAssertEqual(service.lastStart?.applicant.birthYear, 1990)
        XCTAssertEqual(service.lastStart?.applicant.birthMonth, 4)
        XCTAssertEqual(service.lastStart?.applicant.birthDay, 2)
        XCTAssertEqual(service.lastStart?.applicant.countryCode, "NL")
        XCTAssertEqual(service.lastHeaders["Authorization"], ["Bearer tok"])
    }

    func testUploadSendsThePhotoKind() async throws {
        let service = FakeService()
        let client = RealKycClient(interface: service)
        try await client.upload(sessionID: "v1", photo: .selfie, jpeg: Data([0xFF, 0xD8]))
        XCTAssertEqual(service.lastUpload?.photo, .selfie)
        XCTAssertEqual(service.lastUpload?.verificationID, "v1")
        XCTAssertEqual(service.lastUpload?.jpeg, Data([0xFF, 0xD8]))
        try await client.upload(sessionID: "v1", photo: .documentFront, jpeg: Data([1]))
        XCTAssertEqual(service.lastUpload?.photo, .documentFront)
    }

    func testSubmitMapsStatesToOutcomes() async throws {
        let cases: [(Borderless_Kyc_V1_VerificationState, KycOutcome)] = [
            (.verified, .approved), (.pending, .needsReview), (.manualReview, .needsReview),
            (.retryRequired, .rejected), (.rejected, .rejected),
        ]
        for (state, expected) in cases {
            let service = FakeService()
            service.submit.status = status(state)
            let outcome = try await RealKycClient(interface: service).submit(sessionID: "v1")
            XCTAssertEqual(outcome, expected, "\(state)")
            XCTAssertEqual(service.lastSubmit?.verificationID, "v1")
        }
    }

    func testCurrentStatusMapsStates() async throws {
        let cases: [(Borderless_Kyc_V1_VerificationState, VerificationStatus)] = [
            (.notStarted, .notStarted), (.pending, .pending), (.manualReview, .pending),
            (.verified, .verified), (.retryRequired, .notStarted), (.rejected, .notStarted),
        ]
        for (state, expected) in cases {
            let service = FakeService()
            service.status.status = status(state)
            let got = try await RealKycClient(interface: service).currentStatus()
            XCTAssertEqual(got, expected, "\(state)")
        }
    }

    func testServerErrorsMapToKycErrors() async {
        let cases: [(Code, KycError)] = [(.notFound, .invalidSession), (.failedPrecondition, .invalidSession), (.invalidArgument, .invalidSession),
                                         (.unavailable, .network), (.unauthenticated, .network)]
        for (code, expected) in cases {
            let service = FakeService()
            service.error = ConnectError(code: code, message: "x", exception: nil, details: [], metadata: [:])
            do {
                _ = try await RealKycClient(interface: service).submit(sessionID: "v1")
                XCTFail("\(code): expected an error")
            } catch {
                XCTAssertEqual(error as? KycError, expected, "\(code)")
            }
        }
    }

    func testATokenFailureIsANetworkError() async {
        struct Expired: Error {}
        let client = RealKycClient(interface: FakeService(), token: { throw Expired() })
        do {
            _ = try await client.currentStatus()
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual(error as? KycError, .network)
        }
    }

    func testStubReportsItsDecisionAsStatus() async throws {
        let stub = StubKycClient(latency: .zero)
        let before = try await stub.currentStatus()
        XCTAssertEqual(before, .notStarted)
        let id = try await stub.start(document: .passport, applicant: applicant)
        try await stub.upload(sessionID: id, photo: .documentFront, jpeg: Data([1]))
        try await stub.upload(sessionID: id, photo: .selfie, jpeg: Data([1]))
        _ = try await stub.submit(sessionID: id)
        let after = try await stub.currentStatus()
        XCTAssertEqual(after, .verified)
    }
}
