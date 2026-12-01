import BorderlessAPI
import Connect
import XCTest
@testable import BorderlessNetworking

/// The real quotes and transfers clients against canned services: what goes on
/// the wire (token, recipient naming, idempotency key) and how replies read.
final class RealSendingTests: XCTestCase {
    private func money(_ currency: String, _ minor: Int64) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = currency
        value.minorUnits = minor
        return value
    }

    private func fail<T: ProtobufMessage>(_ code: Code) -> ResponseMessage<T> {
        ResponseMessage(code: code, result: .failure(ConnectError(code: code, message: "x")))
    }

    // MARK: Quotes

    private final class FakeQuotes: Borderless_Quotes_V1_QuotesServiceClientInterface, @unchecked Sendable {
        var quote = Borderless_Quotes_V1_GetQuoteResponse()
        var lockedFor: Int32 = 900
        var error: Code?
        private(set) var headers: Connect.Headers = [:]
        private(set) var asked: Borderless_Quotes_V1_GetQuoteRequest?

        func getQuote(request: Borderless_Quotes_V1_GetQuoteRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Quotes_V1_GetQuoteResponse> {
            asked = request; self.headers = headers
            if let error { return ResponseMessage(code: error, result: .failure(ConnectError(code: error, message: "x"))) }
            return ResponseMessage(result: .success(quote))
        }
        func lockRate(request: Borderless_Quotes_V1_LockRateRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Quotes_V1_LockRateResponse> {
            if let error { return ResponseMessage(code: error, result: .failure(ConnectError(code: error, message: "x"))) }
            var reply = Borderless_Quotes_V1_LockRateResponse(); reply.quoteID = request.quoteID; reply.lockedForSeconds = lockedFor
            return ResponseMessage(result: .success(reply))
        }
        func getLockedQuote(request: Borderless_Quotes_V1_GetLockedQuoteRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Quotes_V1_GetLockedQuoteResponse> {
            ResponseMessage(code: .unimplemented, result: .failure(ConnectError(code: .unimplemented, message: "not for the app")))
        }
    }

    private func quotes(_ service: FakeQuotes) -> RealQuotesClient {
        RealQuotesClient(interface: service, token: { "tok-1" })
    }

    func testAQuoteShowsTheServersFigures_andSendsTheToken() async throws {
        let service = FakeQuotes()
        service.quote.quoteID = "q-1"
        service.quote.sendAmount = money("EUR", 5_000)
        service.quote.fee = money("EUR", 75)
        service.quote.exchangeRate = 165
        service.quote.receiveAmount = money("ETB", 813_000)
        service.quote.validForSeconds = 60

        let quote = try await quotes(service).getQuote(send: .eur(5_000))

        XCTAssertEqual(quote.id, "q-1")
        XCTAssertEqual(quote.fee, .eur(75))
        XCTAssertEqual(quote.receive, .etb(813_000))
        XCTAssertEqual(quote.validFor, .seconds(60))
        XCTAssertFalse(quote.isLocked)
        XCTAssertEqual(service.asked?.sendAmount.minorUnits, 5_000)
        XCTAssertEqual(service.headers["Authorization"], ["Bearer tok-1"])
    }

    func testLockingKeepsTheQuotedFiguresAndMarksThemLocked() async throws {
        let service = FakeQuotes()
        service.quote.quoteID = "q-1"
        service.quote.sendAmount = money("EUR", 5_000)
        service.quote.receiveAmount = money("ETB", 813_000)
        let client = quotes(service)
        _ = try await client.getQuote(send: .eur(5_000))

        let locked = try await client.lockRate(quoteID: "q-1")

        XCTAssertTrue(locked.isLocked)
        XCTAssertEqual(locked.validFor, .seconds(900))
        XCTAssertEqual(locked.receive, .etb(813_000), "a lock never changes the figures the sender saw")
    }

    func testLockingAQuoteThisClientNeverIssuedIsExpired() async {
        do { _ = try await quotes(FakeQuotes()).lockRate(quoteID: "nope"); XCTFail("should throw") } catch { XCTAssertEqual(error as? QuoteError, .expired) }
    }

    func testQuoteErrorsReadAsTheAppExpectsThem() async {
        let service = FakeQuotes()
        let client = quotes(service)
        for (code, want) in [(Code.invalidArgument, QuoteError.amountTooSmall), (.failedPrecondition, .expired), (.unavailable, .network)] {
            service.error = code
            do { _ = try await client.getQuote(send: .eur(1)); XCTFail("should throw") } catch { XCTAssertEqual(error as? QuoteError, want, "\(code)") }
        }
    }

    // MARK: Transfers

    private final class FakeTransfers: Borderless_Transfers_V1_TransfersServiceClientInterface, @unchecked Sendable {
        var created = Borderless_Transfers_V1_Transfer()
        var statuses: [Borderless_Transfers_V1_Status] = []
        var error: Code?
        var listed: [Borderless_Transfers_V1_Transfer] = []
        private(set) var createRequest: Borderless_Transfers_V1_CreateTransferRequest?
        private(set) var headers: Connect.Headers = [:]
        private(set) var polls = 0

        func createTransfer(request: Borderless_Transfers_V1_CreateTransferRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Transfers_V1_CreateTransferResponse> {
            createRequest = request; self.headers = headers
            if let error { return ResponseMessage(code: error, result: .failure(ConnectError(code: error, message: "x"))) }
            var reply = Borderless_Transfers_V1_CreateTransferResponse(); reply.transfer = created
            return ResponseMessage(result: .success(reply))
        }
        func getTransfer(request: Borderless_Transfers_V1_GetTransferRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Transfers_V1_GetTransferResponse> {
            var transfer = created
            transfer.status = statuses[min(polls, statuses.count - 1)]
            polls += 1
            var reply = Borderless_Transfers_V1_GetTransferResponse(); reply.transfer = transfer
            return ResponseMessage(result: .success(reply))
        }
        func streamTransferStatus(headers: Connect.Headers) -> any Connect.ServerOnlyAsyncStreamInterface<Borderless_Transfers_V1_StreamTransferStatusRequest, Borderless_Transfers_V1_StreamTransferStatusResponse> {
            fatalError("the public front serves unary calls only; the client must not stream")
        }
        func listTransfers(request: Borderless_Transfers_V1_ListTransfersRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Transfers_V1_ListTransfersResponse> {
            var reply = Borderless_Transfers_V1_ListTransfersResponse(); reply.transfers = listed
            return ResponseMessage(result: .success(reply))
        }
        var cancelled = true
        var cancelError: Code?
        var refundError: Code?
        private(set) var cancelRequest: Borderless_Transfers_V1_CancelTransferRequest?
        private(set) var refundRequest: Borderless_Transfers_V1_RequestRefundRequest?
        func cancelTransfer(request: Borderless_Transfers_V1_CancelTransferRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Transfers_V1_CancelTransferResponse> {
            cancelRequest = request
            if let cancelError { return ResponseMessage(code: cancelError, result: .failure(ConnectError(code: cancelError, message: "x"))) }
            var reply = Borderless_Transfers_V1_CancelTransferResponse(); reply.cancelled = cancelled
            return ResponseMessage(result: .success(reply))
        }
        func requestRefund(request: Borderless_Transfers_V1_RequestRefundRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Transfers_V1_RequestRefundResponse> {
            refundRequest = request
            if let refundError { return ResponseMessage(code: refundError, result: .failure(ConnectError(code: refundError, message: "x"))) }
            var transfer = created; transfer.status = .refunded
            var reply = Borderless_Transfers_V1_RequestRefundResponse(); reply.transfer = transfer
            return ResponseMessage(result: .success(reply))
        }
    }

    private let mom = Recipient(id: "r-1", rail: .telebirr, accountReference: "+251911000000", displayName: "Mom", resolvedName: "Almaz T.")
    private let quote = Quote(id: "q-1", send: .eur(5_000), fee: .eur(75), rate: 165, receive: .etb(813_000), validFor: .seconds(900), isLocked: true)

    private func transfers(_ service: FakeTransfers) -> RealTransfersClient {
        RealTransfersClient(interface: service, recipients: StubRecipientsClient(seed: [mom]), token: { "tok-1" })
    }

    func testCreatingNamesTheRecipientByRailAndAccount_underTheCallersKeyAndToken() async throws {
        let service = FakeTransfers()
        service.created.transferID = "transfer-ab-k1"
        service.created.status = .quoteReserved

        let transfer = try await transfers(service).create(idempotencyKey: "k1", quote: quote, recipient: mom, purpose: .family, payIn: .bank)

        XCTAssertEqual(service.createRequest?.idempotencyKey, "k1")
        XCTAssertEqual(service.createRequest?.quoteID, "q-1")
        XCTAssertEqual(service.createRequest?.recipientID, "telebirr:+251911000000")
        XCTAssertEqual(service.headers["Authorization"], ["Bearer tok-1"])
        XCTAssertEqual(transfer.payIn, .wallet, "whatever was picked, the server pays from the wallet")
    }

    func testUntilTheServerKnowsTheAmounts_theConfirmedOnesStandIn() async throws {
        let service = FakeTransfers() // a transfer that has only just started has no amounts yet
        service.created.transferID = "transfer-ab-k1"

        let transfer = try await transfers(service).create(idempotencyKey: "k1", quote: quote, recipient: mom, purpose: .family, payIn: .wallet)

        XCTAssertEqual(transfer.send, .eur(5_000))
        XCTAssertEqual(transfer.receive, .etb(813_000))
        XCTAssertEqual(transfer.recipientName, "Mom")
    }

    func testItTellsTheAppTheServerSettlesTheWallet() async {
        XCTAssertTrue(transfers(FakeTransfers()).settlesWalletItself)
        XCTAssertFalse(StubTransfersClient(seed: []).settlesWalletItself)
    }

    func testTheTrackerPollsUntilTheTransferEnds_andReportsEachChange() async throws {
        let service = FakeTransfers()
        service.created.transferID = "transfer-ab-k1"
        service.statuses = [.quoteReserved, .quoteReserved, .payInSettled, .payoutPending, .completed]
        let client = transfers(service)
        let start = try await client.create(idempotencyKey: "k1", quote: quote, recipient: mom, purpose: .family, payIn: .wallet)

        var seen: [TransferStatus] = []
        for await update in client.updates(for: start) { seen.append(update.status) }

        XCTAssertEqual(seen, [.payInSettled, .payoutPending, .completed], "a repeat of the same status is not an update")
    }

    func testHistoryNamesPeopleFromTheirRailAndAccount() async throws {
        let service = FakeTransfers()
        var row = Borderless_Transfers_V1_Transfer()
        row.transferID = "transfer-ab-k1"; row.status = .completed; row.recipientID = "telebirr:+251911000000"
        row.sendAmount = money("EUR", 5_000); row.receiveAmount = money("ETB", 813_000)
        service.listed = [row]

        let history = try await transfers(service).history()

        XCTAssertEqual(history.first?.recipientName, "Mom")
        XCTAssertEqual(history.first?.send, .eur(5_000))
    }

    private func transfer(_ status: TransferStatus) -> Transfer {
        Transfer(id: "transfer-ab-k1", status: status, send: .eur(5_000), receive: .etb(813_000), recipientName: "Mom", createdAt: Date(), payIn: .wallet)
    }

    func testCancellingBeforeTheMoneyWasTakenAsksTheServerToCancel_andReportsWhereItEnded() async throws {
        let service = FakeTransfers()
        service.created.transferID = "transfer-ab-k1"
        service.statuses = [.cancelled]

        let ended = try await transfers(service).cancel(transfer(.complianceReview))

        XCTAssertEqual(service.cancelRequest?.transferID, "transfer-ab-k1")
        XCTAssertNil(service.refundRequest)
        XCTAssertEqual(ended.status, .cancelled)
    }

    func testAMoneyTakenCancelEndsRefunded_asTheServerReportsIt() async throws {
        let service = FakeTransfers()
        service.created.transferID = "transfer-ab-k1"
        service.statuses = [.refunded]

        let ended = try await transfers(service).cancel(transfer(.payInPending))

        XCTAssertEqual(ended.status, .refunded, "the screen must say the money is back, not just cancelled")
    }

    func testOnceThePaymentWasReceivedItIsARefundRequest() async throws {
        let service = FakeTransfers()
        service.created.transferID = "transfer-ab-k1"

        let ended = try await transfers(service).cancel(transfer(.payInSettled))

        XCTAssertEqual(service.refundRequest?.transferID, "transfer-ab-k1")
        XCTAssertNil(service.cancelRequest)
        XCTAssertEqual(ended.status, .refunded)
        XCTAssertEqual(ended.send, .eur(5_000), "the sender still sees what they sent")
    }

    func testARefusedCancelIsTooLate() async {
        let service = FakeTransfers()
        let client = transfers(service)
        service.cancelled = false
        do { _ = try await client.cancel(transfer(.complianceReview)); XCTFail("should throw") } catch { XCTAssertEqual(error as? TransferError, .tooLate) }
        service.cancelError = .failedPrecondition
        do { _ = try await client.cancel(transfer(.complianceReview)); XCTFail("should throw") } catch { XCTAssertEqual(error as? TransferError, .tooLate) }
        service.refundError = .failedPrecondition
        do { _ = try await client.cancel(transfer(.payInSettled)); XCTFail("should throw") } catch { XCTAssertEqual(error as? TransferError, .tooLate) }
    }

    func testATransferPastThePayoutIsNeverSentToTheServerToCancel() async {
        let service = FakeTransfers()
        for status in [TransferStatus.payoutPending, .completed] {
            do { _ = try await transfers(service).cancel(transfer(status)); XCTFail("should throw") } catch { XCTAssertEqual(error as? TransferError, .tooLate) }
        }
        XCTAssertNil(service.cancelRequest)
        XCTAssertNil(service.refundRequest)
    }

    func testRefusalsReadAsTheAppExpectsThem() async {
        let service = FakeTransfers()
        let client = transfers(service)
        for (code, want) in [(Code.permissionDenied, TransferError.accountFrozen), (.failedPrecondition, .quoteExpired), (.unavailable, .network)] {
            service.error = code
            do { _ = try await client.create(idempotencyKey: "k", quote: quote, recipient: mom, purpose: .family, payIn: .wallet); XCTFail("should throw") } catch { XCTAssertEqual(error as? TransferError, want, "\(code)") }
        }
    }
}
