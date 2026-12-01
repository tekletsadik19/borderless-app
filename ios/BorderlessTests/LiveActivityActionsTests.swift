import BorderlessNetworking
import XCTest
@testable import Borderless

private final class SpyNotifier: TransferNotifier, @unchecked Sendable {
    private let lock = NSLock()
    private var _seen: [Transfer] = []
    var seen: [Transfer] { lock.withLock { _seen } }
    func transferChanged(_ transfer: Transfer) async { lock.withLock { _seen.append(transfer) } }
    func requestPermissionIfNeeded() async -> Bool { false }
}

@MainActor
final class LiveActivityActionsTests: XCTestCase {
    private func transfer(_ id: String, _ status: TransferStatus) -> Transfer {
        Transfer(id: id, status: status, send: Money(minorUnits: 10_000, currency: "EUR"), receive: Money(minorUnits: 1_650_000, currency: "ETB"), recipientName: "Abebe Kebede", createdAt: Date())
    }

    private func model(seed: [Transfer], notifier: SpyNotifier) -> SendViewModel {
        let deps = SendDependencies(
            quotes: StubQuotesClient(latency: .zero), recipients: StubRecipientsClient(latency: .zero),
            transfers: StubTransfersClient(step: .milliseconds(5), holdDuration: .milliseconds(20), seed: seed),
            wallet: StubWalletClient(seed: [])
        )
        return SendViewModel(deps: deps, notifier: notifier)
    }

    // MARK: Cancel button

    func testCancelButtonShowsOnlyWhileTheMoneyCanStillBeStopped() {
        func state(_ status: TransferStatus) -> TransferActivityAttributes.ContentState {
            TransferLiveActivityNotifier.contentState(for: transfer("t1", status))
        }
        XCTAssertTrue(state(.complianceReview).canCancel)
        XCTAssertTrue(state(.payInPending).canCancel)
        XCTAssertFalse(state(.payoutPending).canCancel, "payout has started")
        XCTAssertFalse(state(.completed).canCancel)
        XCTAssertFalse(state(.cancelled).canCancel)
    }

    func testCancellingFromTheLockScreenStopsTheTransferAndUpdatesTheActivity() async {
        let spy = SpyNotifier()
        let model = model(seed: [transfer("t1", .payInPending)], notifier: spy)
        let stopped = await model.cancelFromOutside(transferID: "t1")
        XCTAssertTrue(stopped)
        XCTAssertEqual(model.transfers.first { $0.id == "t1" }?.status, .cancelled)
        XCTAssertEqual(spy.seen.last?.status, .cancelled, "the Live Activity is told")
    }

    func testCancellingAfterPayoutStartedIsRefused() async {
        let spy = SpyNotifier()
        let model = model(seed: [transfer("t2", .payoutPending)], notifier: spy)
        let stopped = await model.cancelFromOutside(transferID: "t2")
        XCTAssertFalse(stopped)
        XCTAssertEqual(model.transfers.first { $0.id == "t2" }?.status, .payoutPending)
        XCTAssertTrue(spy.seen.isEmpty)
    }

    func testCancellingAnUnknownTransferDoesNothing() async {
        let model = model(seed: [], notifier: SpyNotifier())
        let stopped = await model.cancelFromOutside(transferID: "nope")
        XCTAssertFalse(stopped)
    }

    func testTheButtonPressReachesTheAppEvenIfItAttachesLate() async {
        let bridge = TransferActionBridge()
        let press = Task { await bridge.cancel(transferID: "t9") }
        try? await Task.sleep(for: .milliseconds(150))
        var received: String?
        bridge.attach { id in received = id; return true }
        let result = await press.value
        XCTAssertTrue(result)
        XCTAssertEqual(received, "t9")
    }

    // MARK: Links

    func testLinksOpenTheRightPlace() {
        XCTAssertEqual(DeepLink(URL(string: "borderless://send")!), .send)
        XCTAssertEqual(DeepLink(URL(string: "borderless://add-money")!), .addMoney)
        XCTAssertEqual(DeepLink(URL(string: "borderless://receipt/abc123")!), .receipt(transferID: "abc123"))
    }

    func testOtherLinksAreIgnored() {
        XCTAssertNil(DeepLink(URL(string: "https://example.com/send")!))
        XCTAssertNil(DeepLink(URL(string: "borderless://receipt")!))
        XCTAssertNil(DeepLink(URL(string: "borderless://nonsense")!))
    }
}
