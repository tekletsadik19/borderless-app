import BorderlessNetworking
import XCTest
@testable import Borderless

/// Savings moves money in two halves (the Savings service and the wallet).
/// These tests pin the guarantee that matters: money is never in neither
/// place, never in both, and a retry never moves it twice.
@MainActor
final class SavingsTests: XCTestCase {
    /// Loses the reply to the first call, the way a dropped connection does:
    /// the money moved, but the app never heard back.
    private actor LosesFirstReply: SavingsClient {
        let inner: StubSavingsClient
        private var lost = false
        init(_ inner: StubSavingsClient) { self.inner = inner }
        func overview() async throws -> SavingsOverview { try await inner.overview() }
        func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult {
            let result = try await inner.moveIn(money, key: key)
            if !lost { lost = true; throw SavingsError.network }
            return result
        }
        func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult { try await inner.moveOut(money, key: key) }
    }

    /// Always answers "the partner is down".
    private struct PartnerDown: SavingsClient {
        func overview() async throws -> SavingsOverview { try await StubSavingsClient(latency: .zero).overview() }
        func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult { SavingsMoveResult(balance: .eur(0), failure: .partnerUnavailable) }
        func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult { SavingsMoveResult(balance: .eur(0), failure: .partnerUnavailable) }
    }

    private struct Fixture {
        let model: SavingsViewModel
        let wallet: StubWalletClient
        let savings: any SavingsClient
        let balances: Box
    }

    /// The wallet balances the view model reads, kept in step with the wallet client.
    @MainActor final class Box { var list: [Balance] = [] }

    private func fixture(wallet eur: Int64 = 100_000, savings: Int64 = 0, savingsClient: (@Sendable (StubSavingsClient) -> any SavingsClient)? = nil, walletGate: AccountGate = AccountGate()) async -> Fixture {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: eur)], gate: walletGate)
        let stub = StubSavingsClient(balance: savings, latency: .zero)
        let client = savingsClient?(stub) ?? stub
        let box = Box()
        box.list = (try? await wallet.balances()) ?? []
        let model = SavingsViewModel(client: client, wallet: wallet, balances: { box.list }, reload: { box.list = (try? await wallet.balances()) ?? [] })
        await model.load()
        return Fixture(model: model, wallet: wallet, savings: client, balances: box)
    }

    private func walletEuro(_ f: Fixture) async -> Int64 { ((try? await f.wallet.balances()) ?? []).balance(in: .eur) }

    // MARK: Adding

    func testAddingMovesMoneyFromTheWalletIntoSavings() async throws {
        let f = await fixture()
        let moved = await f.model.moveIn(euros: 200)
        XCTAssertTrue(moved)
        XCTAssertEqual(f.model.savingsBalance, .eur(20_000))
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 80_000)
        let entries = try await f.wallet.entries()
        XCTAssertEqual(entries.first?.kind, .savings(.deposited))
        XCTAssertEqual(entries.first?.money, .eur(20_000))
    }

    func testCannotAddMoreThanTheWalletHoldsAndNothingMoves() async {
        let f = await fixture(wallet: 5_000)
        let moved = await f.model.moveIn(euros: 51)
        XCTAssertFalse(moved)
        XCTAssertNotNil(f.model.message)
        XCTAssertEqual(f.model.savingsBalance, .eur(0))
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 5_000)
    }

    func testWhenSavingsIsDownNothingMovesAndTheMessageSaysSo() async {
        let f = await fixture(savingsClient: { _ in PartnerDown() })
        let moved = await f.model.moveIn(euros: 100)
        XCTAssertFalse(moved)
        XCTAssertTrue(f.model.message?.contains("hasn't moved") == true)
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 100_000)
    }

    func testALostReplyThenARetryMovesTheMoneyOnce() async {
        let f = await fixture(savingsClient: { LosesFirstReply($0) })
        let first = await f.model.moveIn(euros: 150)
        XCTAssertFalse(first, "the app never heard back, so it reports a failure")
        // The money did move on the server, but the wallet was not touched yet.
        let retry = await f.model.moveIn(euros: 150)
        XCTAssertTrue(retry)
        XCTAssertEqual(f.model.savingsBalance, .eur(15_000), "same key, so Savings counted it once")
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 85_000, "and the wallet gave it up once")
    }

    func testIfTheWalletRefusesAfterSavingsAcceptedSavingsHandsItBack() async {
        // Savings is open; the wallet is frozen.
        let f = await fixture(walletGate: AccountGate(frozen: true))
        let moved = await f.model.moveIn(euros: 100)
        XCTAssertFalse(moved)
        let overview = try? await f.savings.overview()
        XCTAssertEqual(overview?.balance, .eur(0), "the money must not be left in Savings")
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 100_000)
        XCTAssertTrue(f.model.message?.contains("on hold") == true)
    }

    // MARK: Withdrawing

    func testWithdrawingPutsMoneyBackInTheWallet() async throws {
        let f = await fixture(wallet: 10_000, savings: 50_000)
        let moved = await f.model.moveOut(euros: 200)
        XCTAssertTrue(moved)
        XCTAssertEqual(f.model.savingsBalance, .eur(30_000))
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 30_000)
        let entries = try await f.wallet.entries()
        XCTAssertEqual(entries.first?.kind, .savings(.withdrawn))
    }

    func testCannotWithdrawMoreThanSavingsHolds() async {
        let f = await fixture(wallet: 10_000, savings: 5_000)
        let moved = await f.model.moveOut(euros: 51)
        XCTAssertFalse(moved)
        XCTAssertEqual(f.model.savingsBalance, .eur(5_000))
        let wallet = await walletEuro(f)
        XCTAssertEqual(wallet, 10_000)
    }

    func testWithdrawingTwiceWithTheSameAmountAfterSuccessIsANewMove() async {
        let f = await fixture(wallet: 0, savings: 50_000)
        _ = await f.model.moveOut(euros: 100)
        _ = await f.model.moveOut(euros: 100)
        XCTAssertEqual(f.model.savingsBalance, .eur(30_000), "a finished move forgets its key, so a second 100 is a second move")
    }

    // MARK: Confirming

    func testDecliningTheConfirmationMovesNothingEitherWay() async {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubSavingsClient(balance: 50_000, latency: .zero)
        let box = Box()
        box.list = (try? await wallet.balances()) ?? []
        let model = SavingsViewModel(client: client, wallet: wallet, balances: { box.list }, confirm: { _ in false })
        await model.load()

        let added = await model.moveIn(euros: 100)
        let withdrawn = await model.moveOut(euros: 100)
        XCTAssertFalse(added)
        XCTAssertFalse(withdrawn)
        XCTAssertEqual(model.message, String(localized: "That wasn't confirmed, so nothing moved."))
        let overview = try? await client.overview()
        XCTAssertEqual(overview?.balance, .eur(50_000))
        let held = ((try? await wallet.balances()) ?? []).balance(in: .eur)
        XCTAssertEqual(held, 100_000)
    }

    func testTheConfirmationNamesWhichWayTheMoneyIsGoing() async {
        var reasons: [String] = []
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubSavingsClient(balance: 50_000, latency: .zero)
        let box = Box()
        box.list = (try? await wallet.balances()) ?? []
        let model = SavingsViewModel(client: client, wallet: wallet, balances: { box.list }, confirm: { reasons.append($0); return true })
        await model.load()
        _ = await model.moveIn(euros: 10)
        _ = await model.moveOut(euros: 10)
        XCTAssertEqual(reasons, [String(localized: "Confirm adding to Savings."), String(localized: "Confirm withdrawing from Savings.")])
    }

    // MARK: Screen state

    func testAnEmptyAccountIsEmptyAndAFundedOneIsNot() async {
        let empty = await fixture()
        XCTAssertTrue(empty.model.isEmpty)
        let funded = await fixture(savings: 10_000)
        XCTAssertFalse(funded.model.isEmpty)
    }

    func testTheRateReadsAsAVariablePercentage() async throws {
        let overview = try await StubSavingsClient.demo(latency: .zero).overview()
        XCTAssertEqual(SavingsFormat.rate(overview, locale: Locale(identifier: "en_US")), "3.00%")
        XCTAssertEqual(SavingsFormat.rate(overview, locale: Locale(identifier: "de_DE")), "3,00%")
    }

    func testTheYearlyEstimateIsFlooredAndNeverAPromiseOfMoreThanTheRateGives() {
        // 500.00 at 3.00%: 15.00 a year.
        XCTAssertEqual(SavingsFormat.yearlyEstimate(balance: .eur(50_000), annualBasisPoints: 300), .eur(1_500))
        // 100.00 at 3.65%: 3.65 a year.
        XCTAssertEqual(SavingsFormat.yearlyEstimate(balance: .eur(10_000), annualBasisPoints: 365), .eur(365))
        // Under a cent floors to nothing; no balance or no rate earns nothing.
        XCTAssertEqual(SavingsFormat.yearlyEstimate(balance: .eur(10), annualBasisPoints: 10), .eur(0))
        XCTAssertEqual(SavingsFormat.yearlyEstimate(balance: .eur(0), annualBasisPoints: 300), .eur(0))
        XCTAssertEqual(SavingsFormat.yearlyEstimate(balance: .eur(50_000), annualBasisPoints: 0), .eur(0))
    }

    func testOnlyAmountsThatFitAreOfferedAsOneTapChips() {
        XCTAssertEqual(SavingsFormat.presets(limitEuros: 1_000), [50, 100, 200, 500])
        XCTAssertEqual(SavingsFormat.presets(limitEuros: 120), [50, 100])
        XCTAssertEqual(SavingsFormat.presets(limitEuros: 30), [])
        XCTAssertEqual(SavingsFormat.presets(limitEuros: 0), [])
    }

    func testSavingsIsOnTheHomeServicesAndCanBeSwitchedOff() {
        XCTAssertTrue(FeatureFlags(arguments: []).services.contains(.savings))
        XCTAssertFalse(FeatureFlags(arguments: ["-FLAG_OFF", "savings"]).services.contains(.savings))
    }
}
