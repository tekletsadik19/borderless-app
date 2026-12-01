import BorderlessAPI
import Connect
import XCTest
@testable import BorderlessNetworking

final class StubSavingsClientTests: XCTestCase {
    private func client(balance: Int64 = 0) -> StubSavingsClient { StubSavingsClient(balance: balance, latency: .zero) }

    func testMovingInRaisesTheBalance() async throws {
        let result = try await client().moveIn(.eur(20_000), key: "a")
        XCTAssertTrue(result.settled)
        XCTAssertEqual(result.balance, .eur(20_000))
    }

    func testRetryingTheSameKeyMovesOnce() async throws {
        let c = client()
        _ = try await c.moveIn(.eur(5_000), key: "same")
        let again = try await c.moveIn(.eur(5_000), key: "same")
        XCTAssertEqual(again.balance, .eur(5_000))
        let overview = try await c.overview()
        XCTAssertEqual(overview.balance, .eur(5_000))
    }

    func testMovingOutMoreThanTheBalanceFailsAndChangesNothing() async throws {
        let c = client(balance: 10_000)
        let result = try await c.moveOut(.eur(10_001), key: "a")
        XCTAssertEqual(result.failure, .insufficientFunds)
        XCTAssertEqual(result.balance, .eur(10_000))
    }

    func testMovingOutLowersTheBalance() async throws {
        let result = try await client(balance: 10_000).moveOut(.eur(4_000), key: "a")
        XCTAssertTrue(result.settled)
        XCTAssertEqual(result.balance, .eur(6_000))
    }

    func testAFrozenAccountMovesNothingEitherWay() async throws {
        let gate = AccountGate(frozen: true)
        let c = StubSavingsClient(balance: 10_000, latency: .zero, gate: gate)
        let into = try await c.moveIn(.eur(100), key: "a")
        let out = try await c.moveOut(.eur(100), key: "b")
        XCTAssertEqual(into.failure, .frozen)
        XCTAssertEqual(out.failure, .frozen)
        XCTAssertEqual(into.balance, .eur(10_000))
    }

    func testRefusesAmountsThatAreNotPositiveEuro() async {
        do { _ = try await client().moveIn(.eur(0), key: "a"); XCTFail() } catch { XCTAssertEqual(error as? SavingsError, .invalidAmount) }
        do { _ = try await client().moveIn(.etb(100), key: "b"); XCTFail() } catch { XCTAssertEqual(error as? SavingsError, .invalidAmount) }
    }

    func testTheDemoSaverIsEarningAVariableRate() async throws {
        let overview = try await StubSavingsClient.demo(latency: .zero).overview()
        XCTAssertEqual(overview.balance, .eur(50_000))
        XCTAssertEqual(overview.annualBasisPoints, 300)
        XCTAssertEqual(overview.ratePercent, 3)
        XCTAssertTrue(overview.rateAvailable)
        XCTAssertEqual(overview.recentCredits.count, 4)
        // 500.00 at 3.00% a year, floored to a whole cent a day: 4 cents.
        XCTAssertEqual(overview.recentCredits.first?.amount, .eur(4))
        XCTAssertNotNil(overview.recentCredits.first?.date)
    }
}

final class RealSavingsClientTests: XCTestCase {
    /// A canned service: returns what it is told, records the last request.
    private final class FakeService: Borderless_Savings_V1_SavingsServiceClientInterface, @unchecked Sendable {
        var overview = Borderless_Savings_V1_GetSavingsResponse()
        var move = Borderless_Savings_V1_MoveToSavingsResponse()
        var withdraw = Borderless_Savings_V1_WithdrawFromSavingsResponse()
        var error: ConnectError?
        private(set) var lastMove: Borderless_Savings_V1_MoveToSavingsRequest?
        private(set) var lastWithdraw: Borderless_Savings_V1_WithdrawFromSavingsRequest?
        private(set) var lastHeaders: Connect.Headers = [:]

        private func reply<T: ProtobufMessage>(_ message: T) -> ResponseMessage<T> {
            if let error { return ResponseMessage(code: error.code, result: .failure(error)) }
            return ResponseMessage(result: .success(message))
        }

        func getSavings(request: Borderless_Savings_V1_GetSavingsRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Savings_V1_GetSavingsResponse> { lastHeaders = headers; return reply(overview) }
        func moveToSavings(request: Borderless_Savings_V1_MoveToSavingsRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Savings_V1_MoveToSavingsResponse> { lastMove = request; return reply(move) }
        func withdrawFromSavings(request: Borderless_Savings_V1_WithdrawFromSavingsRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Savings_V1_WithdrawFromSavingsResponse> { lastWithdraw = request; return reply(withdraw) }
        func setPotYield(request: Borderless_Savings_V1_SetPotYieldRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Savings_V1_SetPotYieldResponse> { reply(Borderless_Savings_V1_SetPotYieldResponse()) }
    }

    private func money(_ minor: Int64) -> Borderless_Common_V1_Money {
        var m = Borderless_Common_V1_Money(); m.currencyCode = "EUR"; m.minorUnits = minor; return m
    }

    func testOverviewMapsBalanceRateAndCredits() async throws {
        let service = FakeService()
        service.overview.balance = money(15_001)
        service.overview.annualBasisPoints = 300
        service.overview.rateAsOfUnix = 1_793_269_917
        service.overview.earnedThisMonth = money(1)
        service.overview.yieldEnabled = true
        var credit = Borderless_Savings_V1_YieldCredit(); credit.amount = money(1); credit.date = "2026-10-29"
        service.overview.recentCredits = [credit]

        let overview = try await RealSavingsClient(interface: service).overview()
        XCTAssertEqual(overview.balance, .eur(15_001))
        XCTAssertEqual(overview.ratePercent, 3)
        XCTAssertEqual(overview.rateAsOf, Date(timeIntervalSince1970: 1_793_269_917))
        XCTAssertEqual(overview.earnedThisMonth, .eur(1))
        XCTAssertEqual(overview.recentCredits, [YieldCredit(day: "2026-10-29", amount: .eur(1))])
    }

    func testAZeroRateTimestampMeansTheRateIsUnavailable() async throws {
        let overview = try await RealSavingsClient(interface: FakeService()).overview()
        XCTAssertNil(overview.rateAsOf)
        XCTAssertFalse(overview.rateAvailable)
    }

    func testMoveInSendsTheKeyAndAmountAndMapsASettledMove() async throws {
        let service = FakeService()
        service.move.status = .settled
        service.move.savingsBalance = money(20_000)

        let result = try await RealSavingsClient(interface: service).moveIn(.eur(20_000), key: "k-1")
        XCTAssertEqual(service.lastMove?.idempotencyKey, "k-1")
        XCTAssertEqual(service.lastMove?.amount.minorUnits, 20_000)
        XCTAssertEqual(service.lastMove?.amount.currencyCode, "EUR")
        XCTAssertTrue(result.settled)
        XCTAssertEqual(result.balance, .eur(20_000))
    }

    func testEveryFailureReasonMapsToItsCase() async throws {
        let expected: [(String, SavingsFailure)] = [
            ("INSUFFICIENT_FUNDS", .insufficientFunds), ("PARTNER_UNREACHABLE", .partnerUnavailable),
            ("DECLINED", .declined), ("ACCOUNT_FROZEN", .frozen), ("SOMETHING_NEW", .other),
        ]
        for (reason, failure) in expected {
            let service = FakeService()
            service.withdraw.status = .failed
            service.withdraw.failureReason = reason
            service.withdraw.savingsBalance = money(10_000)
            let result = try await RealSavingsClient(interface: service).moveOut(.eur(500), key: "k")
            XCTAssertEqual(result.failure, failure, reason)
            XCTAssertEqual(result.balance, .eur(10_000))
        }
    }

    func testTransportErrorsSurfaceAsNetworkAndBadInputAsInvalidAmount() async {
        let service = FakeService()
        service.error = ConnectError(code: .unavailable, message: "down")
        do { _ = try await RealSavingsClient(interface: service).moveIn(.eur(1), key: "k"); XCTFail() } catch { XCTAssertEqual(error as? SavingsError, .network) }

        service.error = ConnectError(code: .invalidArgument, message: "bad")
        do { _ = try await RealSavingsClient(interface: service).moveIn(.eur(1), key: "k"); XCTFail() } catch { XCTAssertEqual(error as? SavingsError, .invalidAmount) }
    }

    func testEveryCallCarriesTheBearerToken() async throws {
        let service = FakeService()
        _ = try await RealSavingsClient(interface: service, token: { "tok-123" }).overview()
        XCTAssertEqual(service.lastHeaders["Authorization"], ["Bearer tok-123"])
    }

    func testASignedOutSessionFailsAsNetworkWithoutCallingTheServer() async {
        struct SignedOut: Error {}
        let service = FakeService()
        do { _ = try await RealSavingsClient(interface: service, token: { throw SignedOut() }).overview(); XCTFail() } catch { XCTAssertEqual(error as? SavingsError, .network) }
        XCTAssertTrue(service.lastHeaders.isEmpty)
    }
}
