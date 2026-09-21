import BorderlessNetworking
import XCTest
@testable import Borderless

final class SplitTests: XCTestCase {
    func testPartsAlwaysAddUpToTheTotal() {
        for total in [1_000, 10_001, 33_333, 99_999] as [Int64] {
            for weights in [[1, 1], [1, 1, 1], [50, 30, 20], [7, 3], [1, 1, 1, 1, 1, 1, 1]] {
                XCTAssertEqual(SplitCalculator.divide(total: total, weights: weights).reduce(0, +), total, "\(total) \(weights)")
            }
        }
    }

    func testEvenSplitOfAnOddAmountGivesTheCentToOnePerson() {
        XCTAssertEqual(SplitCalculator.divide(total: 10_001, weights: [1, 1]).sorted(), [5_000, 5_001])
    }

    func testPlanShowsFeePerShareAndInTotal() {
        let plan = SplitPlan.make(total: .eur(20_000), people: [("a", "Mom"), ("b", "Sara")], weights: [60, 40])
        XCTAssertEqual(plan.shares.map(\.send.minorUnits), [12_000, 8_000])
        XCTAssertEqual(plan.shares[0].fee.minorUnits, 180)
        XCTAssertEqual(plan.totalFee.minorUnits, plan.shares.reduce(0) { $0 + $1.fee.minorUnits })
        XCTAssertTrue(plan.canConfirm)
    }

    func testNeedsTwoPeopleAndAMinimumPerShare() {
        XCTAssertFalse(SplitPlan.make(total: .eur(20_000), people: [("a", "Mom")], weights: [1]).canConfirm)
        XCTAssertFalse(SplitPlan.make(total: .eur(600), people: [("a", "Mom"), ("b", "Sara")], weights: [99, 1]).canConfirm)
    }

    func testOneFailedShareRefundsOnlyThatShare() async throws {
        let client = StubSplitClient(failing: ["b"])
        let plan = SplitPlan.make(total: .eur(20_000), people: [("a", "Mom"), ("b", "Sara")], weights: [1, 1])
        let outcome = try await client.send(plan, key: "k")
        XCTAssertEqual(outcome.results.map(\.status), [.completed, .refunded])
        XCTAssertEqual(outcome.refunded.minorUnits, 10_000)
        XCTAssertEqual(outcome.failedCount, 1)
    }

    func testRetryWithTheSameKeyReturnsTheSameOutcome() async throws {
        let client = StubSplitClient()
        let plan = SplitPlan.make(total: .eur(20_000), people: [("a", "Mom"), ("b", "Sara")], weights: [1, 1])
        let first = try await client.send(plan, key: "k")
        let second = try await client.send(plan, key: "k")
        XCTAssertEqual(first, second)
    }

    func testFrozenAccountCannotSplit() async {
        let gate = AccountGate(frozen: true)
        let plan = SplitPlan.make(total: .eur(20_000), people: [("a", "Mom"), ("b", "Sara")], weights: [1, 1])
        do { _ = try await StubSplitClient(gate: gate).send(plan, key: "k"); XCTFail() } catch { XCTAssertEqual(error as? SplitError, .accountFrozen) }
    }
}

@MainActor
final class SplitViewModelTests: XCTestCase {
    private func model(failing: Set<String> = [], balance: Int64 = 100_000) -> SplitViewModel {
        let people = StubRecipientsClient.demoRecipients
        return SplitViewModel(split: StubSplitClient(failing: failing), wallet: StubWalletClient(), recipients: people, balance: balance)
    }

    func testEvenPercentSplitBalancesAndCanBeReviewed() {
        let m = model()
        m.setTotal("300")
        m.toggle(m.recipients[0]); m.toggle(m.recipients[1])
        XCTAssertEqual(m.leftToAssign, 0)
        XCTAssertTrue(m.canReview)
    }

    func testPercentsThatDontAddUpBlockReview() {
        let m = model()
        m.setTotal("300")
        m.toggle(m.recipients[0]); m.toggle(m.recipients[1])
        m.setEntry(m.recipients[0].id, "70")
        XCTAssertNotEqual(m.leftToAssign, 0)
        XCTAssertFalse(m.canReview)
    }

    func testConfirmSendsAndReturnsOnlyTheFailedShare() async {
        let m = model()
        let failingID = m.recipients[1].id
        let failing = SplitViewModel(split: StubSplitClient(failing: [failingID]), wallet: StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)]), recipients: m.recipients, balance: 100_000)
        failing.setTotal("200")
        failing.toggle(failing.recipients[0]); failing.toggle(failing.recipients[1])
        failing.review()
        await failing.confirm()
        guard case .done(let outcome) = failing.phase else { return XCTFail("phase \(failing.phase)") }
        XCTAssertEqual(outcome.failedCount, 1)
        XCTAssertEqual(outcome.refunded.minorUnits, 10_000)
    }
}
