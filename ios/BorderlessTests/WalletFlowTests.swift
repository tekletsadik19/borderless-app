import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class WalletFlowTests: XCTestCase {
    // MARK: math

    func testBankTopUpIsFreeAndCardAddsAOnePercentFeeOnTop() {
        let bank = TopUp.quote(amount: .eur(10_000), method: .bank)
        XCTAssertEqual(bank.fee, .eur(0))
        XCTAssertEqual(bank.pay, .eur(10_000))
        let card = TopUp.quote(amount: .eur(10_000), method: .card)
        XCTAssertEqual(card.fee, .eur(100))
        XCTAssertEqual(card.pay, .eur(10_100))
        XCTAssertEqual(card.credited, .eur(10_000), "the typed amount is what lands in the balance")
    }

    func testTopUpLimitsScaleWithTheCurrency() {
        XCTAssertEqual(TopUp.maximum(for: .eur), 500_000)
        XCTAssertGreaterThan(TopUp.maximum(for: .sek), 5_000_000, "SEK is worth far less than EUR")
        XCTAssertLessThan(TopUp.maximum(for: .gbp), 500_000)
    }

    func testExchangeTakesTheFeeFirstThenAppliesTheMidMarketRate() {
        let conversion = Exchange.compute(from: .eur(10_000), to: .usd)
        XCTAssertEqual(conversion.fee, .eur(50))
        XCTAssertEqual(conversion.rate, 165.0 / 142.0, accuracy: 1e-9)
        XCTAssertEqual(conversion.to, Money(minorUnits: Int64((9_950.0 * 165.0 / 142.0).rounded()), currency: "USD"))
    }

    func testConvertingThereAndBackNeverGainsMoney() {
        let out = Exchange.compute(from: .eur(100_000), to: .sek)
        let back = Exchange.compute(from: out.to, to: .eur)
        XCTAssertLessThan(back.to.minorUnits, 100_000)
    }

    // MARK: amount entry

    func testAmountEntryFollowsTheSendScreensRules() {
        var entry = AmountEntry()
        [1, 2, 3, 4, 5, 6].forEach { entry.digit($0) }
        XCTAssertEqual(entry.text, "12345", "five whole digits at most")
        entry.decimal(); entry.decimal()
        [6, 7, 8].forEach { entry.digit($0) }
        XCTAssertEqual(entry.text, "12345.67", "two decimals at most, one point")
        XCTAssertEqual(entry.money(in: .usd), Money(minorUnits: 1_234_567, currency: "USD"))
        entry.delete()
        XCTAssertEqual(entry.text, "12345.6")
    }

    func testLeadingZeroIsReplacedAndEmptyIsNoAmount() {
        var entry = AmountEntry()
        XCTAssertNil(entry.money(in: .eur))
        entry.digit(0); entry.digit(7)
        XCTAssertEqual(entry.text, "7")
        entry = AmountEntry(); entry.decimal()
        XCTAssertEqual(entry.text, "0.")
        XCTAssertNil(entry.money(in: .eur))
    }

    // MARK: add money

    private func addMoney(_ wallet: StubWalletClient, balances: [Balance]) -> AddMoneyViewModel {
        AddMoneyViewModel(client: wallet, currency: .eur, balances: { balances }, reload: {})
    }

    func testAddingMoneyCreditsTheBalanceAndReportsTheNewOne() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 10_000)])
        let model = addMoney(wallet, balances: [Balance(currency: .eur, minorUnits: 10_000)])
        [5, 0].forEach(model.digit)
        XCTAssertTrue(model.canSubmit)
        await model.submit()
        guard case .done(let receipt) = model.phase else { return XCTFail("expected done, got \(model.phase)") }
        XCTAssertEqual(receipt.credited, .eur(5_000))
        XCTAssertEqual(receipt.balance, .eur(15_000))
        let held = try await wallet.balances().balance(in: .eur)
        XCTAssertEqual(held, 15_000)
    }

    func testTopUpBelowTheMinimumOrAboveTheMaximumCannotBeSubmitted() {
        let model = addMoney(StubWalletClient(seed: []), balances: [])
        model.digit(3)
        XCTAssertEqual(model.limit, .tooSmall(.eur(500)))
        XCTAssertFalse(model.canSubmit)
        model.delete()
        [9, 9, 9, 9, 9].forEach(model.digit)
        XCTAssertEqual(model.limit, .tooLarge(.eur(500_000)))
        XCTAssertFalse(model.canSubmit)
    }

    // MARK: convert

    func testConvertMovesMoneyBetweenBalancesAtTheQuotedFigures() async throws {
        let seed = [Balance(currency: .eur, minorUnits: 50_000)]
        let wallet = StubWalletClient(seed: seed)
        let model = ConvertViewModel(client: wallet, from: .eur, balances: { seed }, reload: {})
        model.select(to: .usd)
        [1, 0, 0].forEach(model.digit)
        let expected = try XCTUnwrap(model.conversion)
        await model.submit()
        guard case .done(let receipt) = model.phase else { return XCTFail("expected done, got \(model.phase)") }
        XCTAssertEqual(receipt.conversion, expected)
        let after = try await wallet.balances()
        XCTAssertEqual(after.balance(in: .eur), 40_000)
        XCTAssertEqual(after.balance(in: .usd), expected.to.minorUnits)
    }

    func testConvertRefusesMoreThanYouHoldAndLessThanTheMinimum() {
        let seed = [Balance(currency: .eur, minorUnits: 10_000)]
        let model = ConvertViewModel(client: StubWalletClient(seed: seed), from: .eur, balances: { seed }, reload: {})
        [5, 0, 0].forEach(model.digit)
        XCTAssertTrue(model.isOverBalance)
        XCTAssertFalse(model.canSubmit)
        (0..<3).forEach { _ in model.delete() }
        model.digit(2)
        XCTAssertTrue(model.isTooSmall)
        XCTAssertFalse(model.canSubmit)
    }

    func testPickingTheTargetAsTheSourceSwapsInsteadOfConvertingToItself() {
        let seed = [Balance(currency: .eur, minorUnits: 10_000), Balance(currency: .usd, minorUnits: 10_000)]
        let model = ConvertViewModel(client: StubWalletClient(seed: seed), from: .eur, balances: { seed }, reload: {})
        model.select(to: .usd)
        model.select(from: .usd)
        XCTAssertEqual(model.from, .usd)
        XCTAssertEqual(model.to, .eur)
        XCTAssertTrue(model.canSwap)
        model.swap()
        XCTAssertEqual(model.from, .eur)
    }

    func testTheWalletRefusesToConvertMoreThanIsHeld() async {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 1_000)])
        do {
            try await wallet.convert(from: .eur(5_000), to: Money(minorUnits: 5_000, currency: "USD"), reference: "r1")
            XCTFail("should have thrown")
        } catch {
            XCTAssertEqual(error as? WalletError, .insufficientFunds)
        }
    }
}

final class WalletLedgerTests: XCTestCase {
    func testTopUpConversionAndRefundAreListedNewestFirst() async throws {
        let wallet = StubWalletClient()
        try await wallet.credit(.eur(5_000), method: .card, reference: "a")
        try await wallet.convert(from: .eur(1_000), to: Currency.usd.money(1_100), reference: "b")
        try await wallet.refund(.eur(700), reference: "c")
        let entries = try await wallet.entries()
        XCTAssertEqual(entries.map(\.id), ["c", "b", "a"])
        XCTAssertEqual(entries.last?.kind, .topUp(.card))
    }

    func testRepeatedReferenceIsRecordedOnce() async throws {
        let wallet = StubWalletClient()
        try await wallet.credit(.eur(5_000), method: .bank, reference: "same")
        try await wallet.credit(.eur(5_000), method: .bank, reference: "same")
        let entries = try await wallet.entries()
        XCTAssertEqual(entries.count, 1)
    }
}
