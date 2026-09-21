import BorderlessNetworking
import XCTest
@testable import Borderless

final class ActivityTests: XCTestCase {
    private let locale = Locale(identifier: "en_US")
    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        return calendar
    }

    private func date(_ y: Int, _ m: Int, _ d: Int) -> Date {
        calendar.date(from: DateComponents(timeZone: calendar.timeZone, year: y, month: m, day: d, hour: 12))!
    }

    private func transfer(_ id: String, _ when: Date) -> Transfer {
        Transfer(id: id, status: .completed, send: .eur(10_000), receive: .etb(1_600_000), recipientName: "Mom", createdAt: when)
    }

    func testTransfersGroupByMonthNewestFirst() {
        let now = date(2026, 9, 21)
        let list = [transfer("a", date(2026, 9, 20)), transfer("b", date(2026, 9, 2)), transfer("c", date(2026, 8, 30))]
        let groups = ActivityFormat.grouped(list, now: now, locale: locale, calendar: calendar)
        XCTAssertEqual(groups.map(\.title), ["This month", "August"])
        XCTAssertEqual(groups[0].items.map(\.id), ["a", "b"])
    }

    func testInitialsUseTheFirstTwoWords() {
        XCTAssertEqual(ActivityFormat.initials("Brother Dawit Bekele"), "BD")
        XCTAssertEqual(ActivityFormat.initials("Mom"), "M")
    }

    func testStatusTones() {
        XCTAssertEqual(TransferStatus.completed.tone, .done)
        XCTAssertEqual(TransferStatus.refunded.tone, .failed)
        XCTAssertEqual(TransferStatus.complianceReview.tone, .progress)
    }

    func testBannerPriorityPutsVerificationAheadOfPromotions() {
        let campaign = HomeCampaign(id: "meskel-2026", title: "Meskel", date: .now)
        XCTAssertEqual(HomeBanner.next(verification: .notStarted, campaign: campaign, dismissed: []), .verificationNeeded)
        XCTAssertEqual(HomeBanner.next(verification: .pending, campaign: campaign, dismissed: []), .verificationPending)
        XCTAssertEqual(HomeBanner.next(verification: .verified, campaign: campaign, dismissed: []), .campaign(campaign))
        XCTAssertEqual(HomeBanner.next(verification: .verified, campaign: campaign, dismissed: ["meskel-2026"]), .invite)
        XCTAssertNil(HomeBanner.next(verification: .verified, campaign: nil, dismissed: ["invite"]))
    }

    func testFlagsCanSwitchFeaturesOff() {
        let flags = FeatureFlags(arguments: ["-FLAG_OFF", "referral,campaigns,bills,wallet"])
        XCTAssertFalse(flags.referral)
        XCTAssertFalse(flags.wallet)
        XCTAssertFalse(flags.services.contains(.bills))
        XCTAssertTrue(flags.services.contains(.familyPot))
        XCTAssertNil(HomeBanner.next(verification: .verified, campaign: HomeCampaign(id: "x", title: "x", date: .now), dismissed: [], flags: flags))
    }

    func testDemoHistoryComesBackNewestFirst() async throws {
        let client = StubTransfersClient(seed: StubTransfersClient.demoHistory(recipients: StubRecipientsClient.demoRecipients))
        let history = try await client.history()
        XCTAssertEqual(history.count, 6)
        XCTAssertEqual(history, history.sorted { $0.createdAt > $1.createdAt })
    }

    // MARK: wallet

    func testTotalBalanceIsExpressedInEuroAtMidMarket() {
        let balances = [Balance(currency: .eur, minorUnits: 10_000), Balance(currency: .usd, minorUnits: 16_500)]
        // $165 at 142 ETB = 23,430 ETB = EUR 142.00
        XCTAssertEqual(balances.totalInEuro, .eur(24_200))
    }

    func testQuotesUseTheSendCurrencysRateAndFee() {
        let usd = Money(minorUnits: 10_000, currency: "USD")
        let (fee, receive) = StubQuotesClient.compute(send: usd)
        XCTAssertEqual(fee, Money(minorUnits: 150, currency: "USD"))
        XCTAssertEqual(receive, .etb(Int64((9_850.0 * 142).rounded())))
    }

    func testDebitingABalanceIsIdempotentAndNeverGoesNegative() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .usd, minorUnits: 10_000)])
        let amount = Money(minorUnits: 6_000, currency: "USD")
        try await wallet.debit(amount, reference: "t1")
        try await wallet.debit(amount, reference: "t1")
        var left = try await wallet.balances().balance(in: .usd)
        XCTAssertEqual(left, 4_000)
        try await wallet.debit(Money(minorUnits: 9_000, currency: "USD"), reference: "t2")
        left = try await wallet.balances().balance(in: .usd)
        XCTAssertEqual(left, 0)
    }
}
