import BorderlessNetworking
import XCTest
@testable import Borderless

final class MembershipTests: XCTestCase {
    func testFreeQuoteChargesTheStandardFee() async throws {
        let quotes = StubQuotesClient(latency: .zero, membership: MembershipGate(tier: .free))
        let quote = try await quotes.getQuote(send: .eur(10_000))
        XCTAssertEqual(quote.fee, .eur(150))
    }

    func testPremiumQuoteWaivesTheFee() async throws {
        let quotes = StubQuotesClient(latency: .zero, membership: MembershipGate(tier: .premium))
        let quote = try await quotes.getQuote(send: .eur(10_000))
        XCTAssertEqual(quote.fee, .eur(0))
        XCTAssertGreaterThan(quote.receive.minorUnits, StubQuotesClient.compute(send: .eur(10_000)).receive.minorUnits, "waiving the fee means more of the amount converts")
    }

    func testUpgradingAndCancellingUpdatesTheSharedGateImmediately() async throws {
        let gate = MembershipGate()
        let quotes = StubQuotesClient(latency: .zero, membership: gate)
        let membership = StubMembershipClient(gate: gate, latency: .zero)

        var quote = try await quotes.getQuote(send: .eur(10_000))
        XCTAssertEqual(quote.fee, .eur(150))

        _ = try await membership.upgrade()
        quote = try await quotes.getQuote(send: .eur(10_000))
        XCTAssertEqual(quote.fee, .eur(0))

        _ = try await membership.cancel()
        quote = try await quotes.getQuote(send: .eur(10_000))
        XCTAssertEqual(quote.fee, .eur(150), "cancelling reverts pricing")
    }

    @MainActor
    func testViewModelUpgradeNotifiesOnChange() async throws {
        let model = MembershipViewModel(client: StubMembershipClient(latency: .zero))
        var seen: [MembershipTier] = []
        model.onChange = { seen.append($0) }
        await model.load()
        XCTAssertEqual(model.membership?.tier, .free)
        await model.upgrade()
        XCTAssertEqual(seen, [.premium])
        XCTAssertEqual(model.membership?.tier, .premium)
    }
}
