import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class BillPayTests: XCTestCase {
    private func model(flags: FeatureFlags = FeatureFlags(arguments: []), balance: Int64 = 100_000, gate: AccountGate = AccountGate()) -> BillPayViewModel {
        BillPayViewModel(client: StubBillPayClient(gate: gate), wallet: StubWalletClient(gate: gate), flags: flags, balance: balance)
    }

    func testQuoteShowsWhatTheSenderPaysInTheirCurrency() async throws {
        let quote = try await StubBillPayClient().quote(amount: .etb(1_650_000), from: .eur)
        XCTAssertEqual(quote.pay.currency, "EUR")
        XCTAssertEqual(quote.fee.minorUnits, 100)
        XCTAssertEqual(quote.pay.minorUnits, 10_100)
    }

    func testBillerNameIsConfirmedBeforePaymentIsPossible() async {
        let m = model()
        await m.load()
        m.choose(m.billers[0])
        m.reference = "12"
        await m.confirmReference()
        XCTAssertTrue(m.referenceError)
        m.continueToAmount()
        XCTAssertEqual(m.phase, .reference, "cannot move on without a confirmed name")
        m.reference = "204518"
        await m.confirmReference()
        XCTAssertNotNil(m.confirmedName)
        m.continueToAmount()
        XCTAssertEqual(m.phase, .amount)
    }

    func testAFlaggedOffBillerOrCategoryIsHidden() async {
        let m = model(flags: FeatureFlags(arguments: ["-FLAG_OFF", "biller.medical,biller.eeu"]))
        await m.load()
        XCTAssertFalse(m.billers.contains { $0.category == .medical })
        XCTAssertFalse(m.billers.contains { $0.id == "eeu" })
        XCTAssertFalse(m.categories.contains(.medical))
        XCTAssertTrue(m.categories.contains(.school))
    }

    func testSearchNarrowsTheDirectory() async {
        let m = model()
        await m.load()
        m.search = "hospital"
        XCTAssertEqual(Set(m.visible.map(\.category)), [.medical])
    }

    func testPayingProducesAReceiptNamingBillerAndReference() async {
        let m = model()
        await m.load()
        m.choose(m.billers[0])
        m.reference = "204518"
        await m.confirmReference()
        m.continueToAmount()
        m.setAmount("3000"); await m.settleQuote()
        XCTAssertTrue(m.canPay)
        await m.pay()
        guard case .receipt(let receipt) = m.phase else { return XCTFail("\(m.phase)") }
        XCTAssertEqual(receipt.billerName, m.billers[0].name)
        XCTAssertEqual(receipt.reference, "204518")
        XCTAssertNil(receipt.voucherCode)
    }

    func testVoucherGetsAShareableCode() async {
        let m = model()
        await m.load()
        m.choose(m.billers.first { $0.category == .voucher }!)
        m.reference = "911234567"
        await m.confirmReference()
        m.continueToAmount()
        m.setAmount("1000"); await m.settleQuote()
        await m.pay()
        guard case .receipt(let receipt) = m.phase else { return XCTFail() }
        XCTAssertTrue(receipt.voucherCode?.hasPrefix("BL-") == true)
    }

    func testCannotPayMoreThanTheBalanceOrWhileFrozen() async {
        let poor = model(balance: 500)
        await poor.load()
        poor.choose(poor.billers[0]); poor.reference = "204518"
        await poor.confirmReference(); poor.continueToAmount(); poor.setAmount("5000"); await poor.settleQuote()
        XCTAssertFalse(poor.canPay)

        let frozen = model(gate: AccountGate(frozen: true))
        await frozen.load()
        frozen.choose(frozen.billers[0]); frozen.reference = "204518"
        await frozen.confirmReference(); frozen.continueToAmount(); frozen.setAmount("3000"); await frozen.settleQuote()
        await frozen.pay()
        XCTAssertEqual(frozen.phase, .failed)
    }
}
