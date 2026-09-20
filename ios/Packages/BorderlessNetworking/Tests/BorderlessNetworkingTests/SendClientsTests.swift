import XCTest
@testable import BorderlessNetworking

final class SendClientsTests: XCTestCase {
    func testQuoteMatchesBackendArithmetic() async throws {
        // Backend: fee = round(20000 * 0.015) = 300; receive = round(19700 * 165) = 3_250_500
        let quote = try await StubQuotesClient(latency: .zero).getQuote(send: .eur(20_000))
        XCTAssertEqual(quote.fee, .eur(300))
        XCTAssertEqual(quote.receive, .etb(3_250_500))
        XCTAssertEqual(quote.rate, 165.0)
        XCTAssertFalse(quote.isLocked)
    }

    func testFeeIsTakenBeforeConversionAndRoundsHalfAwayFromZero() {
        // 333 * 0.015 = 4.995 -> 5; (333 - 5) * 165 = 54120
        let (fee, receive) = StubQuotesClient.compute(send: .eur(333))
        XCTAssertEqual(fee, .eur(5))
        XCTAssertEqual(receive, .etb(54_120))
    }

    func testTooSmallAmountIsRefused() async {
        do {
            _ = try await StubQuotesClient(latency: .zero).getQuote(send: .eur(499))
            XCTFail("below the minimum must fail")
        } catch { XCTAssertEqual(error as? QuoteError, .amountTooSmall) }
    }

    func testLockingKeepsTheSameFiguresAndUnknownQuotesAreExpired() async throws {
        let client = StubQuotesClient(latency: .zero)
        let quote = try await client.getQuote(send: .eur(10_000))
        let locked = try await client.lockRate(quoteID: quote.id)
        XCTAssertTrue(locked.isLocked)
        XCTAssertEqual(locked.receive, quote.receive)
        XCTAssertEqual(locked.validFor, .seconds(900))
        do {
            _ = try await client.lockRate(quoteID: "nope")
            XCTFail("unknown quote must be expired")
        } catch { XCTAssertEqual(error as? QuoteError, .expired) }
    }

    func testRecipientNameMustBeConfirmedAndUnknownAccountsAreNotFound() async throws {
        let client = StubRecipientsClient(latency: .zero)
        let name = try await client.checkName(rail: .telebirr, accountReference: "0911223344")
        XCTAssertNotNil(name)
        let unknown = try await client.checkName(rail: .telebirr, accountReference: "0911223300")
        XCTAssertNil(unknown)
        do {
            _ = try await client.add(rail: .telebirr, accountReference: "0911223344", displayName: "Mom", confirmedResolvedName: "Somebody Else")
            XCTFail("a mismatched name must be refused")
        } catch { XCTAssertEqual(error as? RecipientError, .nameMismatch) }
        let added = try await client.add(rail: .telebirr, accountReference: "0911223344", displayName: "Mom", confirmedResolvedName: name!)
        let all = try await client.list()
        XCTAssertEqual(all, [added])
    }

    func testCreateTransferIsIdempotentAndNeedsALockedQuote() async throws {
        let quotes = StubQuotesClient(latency: .zero)
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .telebirr, accountReference: "0911223344", displayName: "Mom", resolvedName: "Abebe Kebede")
        let unlocked = try await quotes.getQuote(send: .eur(20_000))
        do {
            _ = try await transfers.create(idempotencyKey: "k", quote: unlocked, recipient: recipient)
            XCTFail("an unlocked quote must be refused")
        } catch { XCTAssertEqual(error as? TransferError, .quoteExpired) }
        let locked = try await quotes.lockRate(quoteID: unlocked.id)
        let first = try await transfers.create(idempotencyKey: "k", quote: locked, recipient: recipient)
        let retry = try await transfers.create(idempotencyKey: "k", quote: locked, recipient: recipient)
        XCTAssertEqual(first.id, retry.id)
    }

    func testTransferWalksTheTimelineToDelivered() async throws {
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .mpesa, accountReference: "0911223344", displayName: "Mom", resolvedName: "X")
        let quote = Quote(id: "q", send: .eur(20_000), fee: .eur(300), rate: 165, receive: .etb(3_250_500), validFor: .seconds(900), isLocked: true)
        let transfer = try await transfers.create(idempotencyKey: "a", quote: quote, recipient: recipient)
        var seen: [TransferStatus] = []
        for await update in transfers.updates(for: transfer) { seen.append(update.status) }
        XCTAssertEqual(seen, [.complianceReview, .payInPending, .payInSettled, .payoutPending, .completed])
    }

    func testFailingPayoutEndsRefunded() async throws {
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .telebirr, accountReference: "0911223999", displayName: "Mom", resolvedName: "X")
        let quote = Quote(id: "q", send: .eur(5_000), fee: .eur(75), rate: 165, receive: .etb(812_625), validFor: .seconds(900), isLocked: true)
        let transfer = try await transfers.create(idempotencyKey: "b", quote: quote, recipient: recipient)
        var last: TransferStatus?
        for await update in transfers.updates(for: transfer) { last = update.status }
        XCTAssertEqual(last, .refunded)
    }
}
