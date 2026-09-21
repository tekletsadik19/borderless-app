import BorderlessNetworking
import SnapshotTesting
import SwiftUI
import XCTest
@testable import Borderless

@MainActor
final class ReportProblemTests: XCTestCase {
    private let long = String(repeating: "a", count: 25)

    private func ready(_ transferID: String? = nil) -> ReportProblemState {
        var s = ReportProblemState(transferID: transferID, idempotencyKey: "k1")
        s = .reduce(s, .selectCategory(.wrongAmount))
        return .reduce(s, .setDescription(long))
    }

    func testValidation() {
        var s = ReportProblemState(idempotencyKey: "k")
        XCTAssertFalse(s.canSubmit)
        s = .reduce(s, .selectCategory(.other))
        s = .reduce(s, .setDescription("short"))
        XCTAssertFalse(s.canSubmit)
        s = .reduce(s, .setDescription(long))
        XCTAssertTrue(s.canSubmit)
        s = .reduce(s, .setDescription(String(repeating: "b", count: 5000)))
        XCTAssertEqual(s.description.count, ReportProblemState.maxLength)
        s = .reduce(s, .setDescription(String(repeating: " ", count: 40)))
        XCTAssertFalse(s.canSubmit)
    }

    func testSubmitIgnoredWhenInvalid() {
        let s = ReportProblemState.reduce(ReportProblemState(), .submit)
        XCTAssertFalse(s.isSubmitting)
    }

    func testSuccessAndFailure() {
        var s = ReportProblemState.reduce(ready(), .submit)
        XCTAssertTrue(s.isSubmitting)
        s = .reduce(s, .submitFailed)
        XCTAssertTrue(s.failed); XCTAssertFalse(s.isSubmitting); XCTAssertNil(s.reference)
        s = .reduce(s, .submit)
        XCTAssertFalse(s.failed)
        s = .reduce(s, .submitted("BL-1"))
        XCTAssertEqual(s.reference, "BL-1")
        s = .reduce(s, .submitted("BL-2"))
        XCTAssertEqual(s.reference, "BL-1")
        XCTAssertFalse(ReportProblemState.reduce(s, .submit).isSubmitting)
    }

    func testRetryKeepsOneReference() async {
        let client = StubSupportClient(failures: 1)
        let model = ReportProblemViewModel(client: client, state: ready("t1"))
        await model.submit()
        XCTAssertTrue(model.state.failed)
        await model.submit()
        let ref = model.state.reference
        XCTAssertEqual(ref, StubSupportClient.reference(for: "k1"))
        let count = await client.submissions.count
        XCTAssertEqual(count, 1)
    }

    func testPrefillFromReceipt() {
        let t = Transfer(id: "tr_9", status: .completed, send: Money(minorUnits: 5000, currency: "EUR"), receive: Money(minorUnits: 800_000, currency: "EUR"), recipientName: "Sara", createdAt: Date(timeIntervalSince1970: 0))
        XCTAssertEqual(ReportProblemViewModel(transferID: t.id).state.transferID, "tr_9")
        XCTAssertNil(ReportProblemViewModel().state.transferID)
    }

    func testStubDeterminism() async throws {
        let report = ProblemReport(category: .other, transferID: nil, description: long, hasAttachment: true)
        let a = try await StubSupportClient().submit(report, idempotencyKey: "x")
        let b = try await StubSupportClient().submit(report, idempotencyKey: "x")
        let c = try await StubSupportClient().submit(report, idempotencyKey: "y")
        XCTAssertEqual(a, b); XCTAssertNotEqual(a, c)
        XCTAssertTrue(a.hasPrefix("BL-"))
    }
}
