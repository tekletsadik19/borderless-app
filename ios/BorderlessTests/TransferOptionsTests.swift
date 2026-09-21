import BorderlessNetworking
import XCTest

final class TransferOptionsTests: XCTestCase {
    private func quote(_ send: Money) -> Quote {
        let (fee, receive) = StubQuotesClient.compute(send: send)
        return Quote(id: "q", send: send, fee: fee, rate: 165, receive: receive, validFor: .seconds(900), isLocked: true)
    }

    private let mom = Recipient(id: "r", rail: .telebirr, accountReference: "911223344", displayName: "Mom", resolvedName: "Tigist Alemu")

    func testOnlyCardCarriesAFeeAndRefundTimesDependOnWhereTheMoneyGoesBack() {
        XCTAssertEqual(PayInMethod.card.fee(on: .eur(20_000)), .eur(200))
        XCTAssertEqual(PayInMethod.bank.fee(on: .eur(20_000)), .eur(0))
        XCTAssertEqual(PayInMethod.wallet.fee(on: .eur(20_000)), .eur(0))
        XCTAssertNil(PayInMethod.wallet.refundBusinessDays, "instant")
        XCTAssertEqual(PayInMethod.card.refundBusinessDays, 3...5)
    }

    func testCancelIsOnlyPossibleBeforePayoutStarts() {
        for status in [TransferStatus.quoteReserved, .complianceReview, .payInPending, .payInSettled] { XCTAssertTrue(status.canCancel, "\(status)") }
        for status in [TransferStatus.payoutPending, .completed, .failed, .cancelled, .refunded] { XCTAssertFalse(status.canCancel, "\(status)") }
    }

    func testCreatingATransferKeepsItsPurposeAndPayIn() async throws {
        let client = StubTransfersClient(step: .milliseconds(1))
        let created = try await client.create(idempotencyKey: "k", quote: quote(.eur(20_000)), recipient: mom, purpose: .medical, payIn: .card)
        XCTAssertEqual(created.purpose, .medical)
        XCTAssertEqual(created.payIn, .card)
        XCTAssertEqual(created.with(status: .completed).payIn, .card, "status updates keep the details")
    }

    func testCancellingBeforePayoutMarksItCancelledAndStopsTheProgress() async throws {
        let client = StubTransfersClient(step: .milliseconds(80), holdDuration: .milliseconds(400))
        let created = try await client.create(idempotencyKey: "k", quote: quote(.eur(200_000)), recipient: mom, purpose: .family, payIn: .bank)
        let updates = client.updates(for: created)
        let cancelled = try await client.cancel(created)
        XCTAssertEqual(cancelled.status, .cancelled)
        var last: TransferStatus?
        for await update in updates { last = update.status }
        XCTAssertEqual(last, .cancelled, "the stream ends cancelled, never delivered")
    }

    func testCancellingAfterPayoutHasStartedIsTooLate() async throws {
        let client = StubTransfersClient(step: .milliseconds(5), holdDuration: .milliseconds(5))
        let created = try await client.create(idempotencyKey: "k", quote: quote(.eur(20_000)), recipient: mom, purpose: .family, payIn: .bank)
        for await update in client.updates(for: created) where update.status == .payoutPending { break }
        do {
            _ = try await client.cancel(created)
            XCTFail("should be too late")
        } catch {
            XCTAssertEqual(error as? TransferError, .tooLate)
        }
    }

    func testRefundPutsMoneyBackOnceEvenIfAskedTwice() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 10_000)])
        try await wallet.debit(.eur(4_000), reference: "t1")
        try await wallet.refund(.eur(4_000), reference: "refund-t1")
        try await wallet.refund(.eur(4_000), reference: "refund-t1")
        let held = try await wallet.balances().balance(in: .eur)
        XCTAssertEqual(held, 10_000)
    }
}
