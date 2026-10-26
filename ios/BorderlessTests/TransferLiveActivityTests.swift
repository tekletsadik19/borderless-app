import BorderlessNetworking
import XCTest
@testable import Borderless

final class TransferLiveActivityTests: XCTestCase {
    private func transfer(_ status: TransferStatus) -> Transfer {
        Transfer(id: "t1", status: status, send: Money(minorUnits: 10_000, currency: "USD"), receive: Money(minorUnits: 1_650_000, currency: "ETB"), recipientName: "Abebe Kebede", createdAt: Date())
    }

    private func state(_ status: TransferStatus) -> TransferActivityAttributes.ContentState {
        TransferLiveActivityNotifier.contentState(for: transfer(status))
    }

    func testStagesFollowTheTransfer() {
        XCTAssertEqual(state(.complianceReview).stage, 0)
        XCTAssertEqual(state(.payInPending).stage, 1)
        XCTAssertEqual(state(.payoutPending).stage, 2)
        XCTAssertEqual(state(.completed).stage, 3)
    }

    func testPhases() {
        XCTAssertEqual(state(.payInPending).phase, .inProgress)
        XCTAssertEqual(state(.completed).phase, .delivered)
        XCTAssertEqual(state(.failed).phase, .stopped)
        XCTAssertEqual(state(.cancelled).phase, .stopped)
    }

    func testLockScreenNeverCarriesAmounts() {
        let headline = state(.payoutPending).headline
        XCTAssertFalse(headline.contains("100"))
        XCTAssertFalse(headline.contains("1,650"))
    }

    func testFirstNameOnly() {
        XCTAssertEqual(TransferLiveActivityNotifier.firstName("Abebe Kebede"), "Abebe")
        XCTAssertEqual(TransferLiveActivityNotifier.firstName("Mom"), "Mom")
    }
}
