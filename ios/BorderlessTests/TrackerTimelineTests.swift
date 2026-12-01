import BorderlessNetworking
import XCTest
@testable import Borderless

final class TrackerTimelineTests: XCTestCase {
    private func marks(_ status: TransferStatus) -> [TrackerMark] {
        TrackerStage.allCases.map { TrackerTimeline.mark($0, for: status) }
    }

    func testSafetyCheckIsActiveFirst() {
        XCTAssertEqual(marks(.complianceReview), [.active, .pending, .pending, .pending])
    }

    func testCollectingFollowsSafety() {
        XCTAssertEqual(marks(.payInPending), [.done, .active, .pending, .pending])
    }

    func testSendingCoversSettledAndPayout() {
        XCTAssertEqual(marks(.payInSettled), [.done, .done, .active, .pending])
        XCTAssertEqual(marks(.payoutPending), [.done, .done, .active, .pending])
    }

    func testCompletedIsAllDone() {
        XCTAssertEqual(marks(.completed), [.done, .done, .done, .done])
    }

    func testFailedPayoutMarksSendingFailed() {
        XCTAssertEqual(marks(.failed), [.done, .done, .failed, .pending])
        XCTAssertEqual(marks(.refunded), [.done, .done, .failed, .pending])
    }

    func testCancelledClaimsNoProgress() {
        XCTAssertEqual(marks(.cancelled), [.pending, .pending, .pending, .pending])
    }

    func testQuoteReservedHasNoProgress() {
        XCTAssertEqual(marks(.quoteReserved), [.pending, .pending, .pending, .pending])
    }
}
