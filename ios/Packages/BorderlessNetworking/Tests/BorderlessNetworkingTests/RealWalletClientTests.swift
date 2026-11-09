import BorderlessAPI
import Connect
import XCTest
@testable import BorderlessNetworking

final class RealWalletClientTests: XCTestCase {
    /// A canned service: returns what it is told, records the last requests and headers.
    private final class FakeService: Borderless_Wallet_V1_WalletServiceClientInterface, @unchecked Sendable {
        var balances = Borderless_Wallet_V1_GetBalancesResponse()
        var entries = Borderless_Wallet_V1_ListEntriesResponse()
        var topUp = Borderless_Wallet_V1_TopUpResponse()
        var debit = Borderless_Wallet_V1_DebitResponse()
        var refund = Borderless_Wallet_V1_RefundResponse()
        var convert = Borderless_Wallet_V1_ConvertResponse()
        var error: ConnectError?
        private(set) var lastTopUp: Borderless_Wallet_V1_TopUpRequest?
        private(set) var lastDebit: Borderless_Wallet_V1_DebitRequest?
        private(set) var lastConvert: Borderless_Wallet_V1_ConvertRequest?
        private(set) var lastHeaders: Connect.Headers = [:]
        private(set) var calls = 0

        private func reply<T: ProtobufMessage>(_ message: T, _ headers: Connect.Headers) -> ResponseMessage<T> {
            lastHeaders = headers
            calls += 1
            if let error { return ResponseMessage(code: error.code, result: .failure(error)) }
            return ResponseMessage(result: .success(message))
        }

        func getBalances(request: Borderless_Wallet_V1_GetBalancesRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_GetBalancesResponse> { reply(balances, headers) }
        func listEntries(request: Borderless_Wallet_V1_ListEntriesRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_ListEntriesResponse> { reply(entries, headers) }
        func topUp(request: Borderless_Wallet_V1_TopUpRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_TopUpResponse> { lastTopUp = request; return reply(topUp, headers) }
        func debit(request: Borderless_Wallet_V1_DebitRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_DebitResponse> { lastDebit = request; return reply(debit, headers) }
        func refund(request: Borderless_Wallet_V1_RefundRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_RefundResponse> { reply(refund, headers) }
        func convert(request: Borderless_Wallet_V1_ConvertRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Wallet_V1_ConvertResponse> { lastConvert = request; return reply(convert, headers) }
    }

    private func money(_ currency: String, _ minor: Int64) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = currency
        value.minorUnits = minor
        return value
    }

    func testBalancesMapToCurrenciesAndSkipOnesTheAppDoesNotKnow() async throws {
        let service = FakeService()
        service.balances.balances = [money("EUR", 12_000), money("SEK", 500), money("JPY", 9)]
        let balances = try await RealWalletClient(interface: service).balances()
        XCTAssertEqual(balances, [Balance(currency: .eur, minorUnits: 12_000), Balance(currency: .usd, minorUnits: 0), Balance(currency: .sek, minorUnits: 500)])
    }

    func testEntriesMapEveryKindAndKeepTheirDetail() async throws {
        let service = FakeService()
        var topUp = Borderless_Wallet_V1_WalletEntry()
        topUp.id = "t"; topUp.kind = .topUp; topUp.method = .card; topUp.money = money("EUR", 5_000); topUp.createdAtUnix = 1_700_000_000
        var refund = Borderless_Wallet_V1_WalletEntry()
        refund.id = "r"; refund.kind = .refund; refund.money = money("EUR", 2_000)
        var conversion = Borderless_Wallet_V1_WalletEntry()
        conversion.id = "c"; conversion.kind = .conversion; conversion.money = money("EUR", 10_000); conversion.counterMoney = money("USD", 11_562)
        var unknown = Borderless_Wallet_V1_WalletEntry()
        unknown.id = "u"
        service.entries.entries = [conversion, refund, topUp, unknown]

        let entries = try await RealWalletClient(interface: service).entries()
        XCTAssertEqual(entries.map(\.id), ["c", "r", "t"], "an entry kind the app does not know is dropped, not shown wrong")
        XCTAssertEqual(entries[0].kind, .conversion(to: .init(minorUnits: 11_562, currency: "USD")))
        XCTAssertEqual(entries[2].kind, .topUp(.card))
        XCTAssertEqual(entries[2].money, .eur(5_000))
        XCTAssertEqual(entries[2].date, Date(timeIntervalSince1970: 1_700_000_000))
    }

    func testTopUpSendsTheReferenceMethodAndAmount() async throws {
        let service = FakeService()
        service.topUp.status = .settled
        try await RealWalletClient(interface: service).credit(.eur(5_000), method: .card, reference: "ref-1")
        XCTAssertEqual(service.lastTopUp?.idempotencyKey, "ref-1")
        XCTAssertEqual(service.lastTopUp?.method, .card)
        XCTAssertEqual(service.lastTopUp?.amount.minorUnits, 5_000)
    }

    func testADeclinedTopUpThrows() async {
        let service = FakeService()
        service.topUp.status = .failed
        service.topUp.failureReason = "DECLINED"
        do { try await RealWalletClient(interface: service).credit(.eur(5_000), method: .card, reference: "r"); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .network) }
    }

    func testAnOverdrawnDebitIsInsufficientFunds() async {
        let service = FakeService()
        service.debit.status = .failed
        service.debit.failureReason = "INSUFFICIENT_FUNDS"
        do { try await RealWalletClient(interface: service).debit(.eur(1), reference: "r"); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .insufficientFunds) }
    }

    func testAConversionAnswersWithTheAmountsItWasGiven() async throws {
        let service = FakeService()
        service.convert.status = .settled
        try await RealWalletClient(interface: service).convert(from: .eur(10_000), to: Money(minorUnits: 11_562, currency: "USD"), reference: "c")
        XCTAssertEqual(service.lastConvert?.from.minorUnits, 10_000)
        XCTAssertEqual(service.lastConvert?.to.currencyCode, "USD")
    }

    func testTheSavingsMovesAreLeftToTheSavingsService() async throws {
        let service = FakeService()
        let client = RealWalletClient(interface: service)
        try await client.moveToSavings(.eur(4_000), reference: "a")
        try await client.returnFromSavings(.eur(1_000), reference: "b")
        XCTAssertEqual(service.calls, 0, "the Savings service posts these to the ledger itself; posting here too would take the money twice")
    }

    func testEveryCallCarriesTheBearerToken() async throws {
        let service = FakeService()
        _ = try await RealWalletClient(interface: service, token: { "tok-123" }).balances()
        XCTAssertEqual(service.lastHeaders["Authorization"], ["Bearer tok-123"])
    }

    func testASignedOutSessionFailsAsNetworkWithoutCallingTheServer() async {
        struct SignedOut: Error {}
        let service = FakeService()
        do { _ = try await RealWalletClient(interface: service, token: { throw SignedOut() }).balances(); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .network) }
        XCTAssertEqual(service.calls, 0)
    }

    func testAServerErrorIsANetworkError() async {
        let service = FakeService()
        service.error = ConnectError(code: .unavailable, message: "down", exception: nil, details: [], metadata: [:])
        do { _ = try await RealWalletClient(interface: service).balances(); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .network) }
    }
}
