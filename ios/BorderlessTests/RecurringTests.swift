import BorderlessNetworking
import XCTest
@testable import Borderless

final class RecurringTests: XCTestCase {
    private var calendar: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        return c
    }

    private func date(_ y: Int, _ m: Int, _ d: Int, hour: Int = 12) -> Date {
        calendar.date(from: DateComponents(year: y, month: m, day: d, hour: hour))!
    }

    func testMonthlyRunsNextMonthWhenTheDayHasPassed() {
        let next = RecurringFrequency.monthly(day: 5).nextRun(after: date(2026, 9, 21), calendar: calendar)
        XCTAssertEqual(calendar.dateComponents([.year, .month, .day, .hour], from: next), DateComponents(year: 2026, month: 10, day: 5, hour: 9))
    }

    func testMonthlyLaterThisMonth() {
        let next = RecurringFrequency.monthly(day: 28).nextRun(after: date(2026, 9, 21), calendar: calendar)
        XCTAssertEqual(calendar.component(.month, from: next), 9)
        XCTAssertEqual(calendar.component(.day, from: next), 28)
    }

    func testWeeklyLandsOnTheWeekday() {
        let next = RecurringFrequency.weekly(weekday: 6).nextRun(after: date(2026, 9, 21), calendar: calendar)
        XCTAssertEqual(calendar.component(.weekday, from: next), 6)
        XCTAssertGreaterThan(next, date(2026, 9, 21))
    }

    func testCreateIsIdempotentPerKey() async throws {
        let client = StubRecurringClient()
        let a = try await client.create(recipientID: "r", recipientName: "Mom", amount: .eur(10_000), frequency: .monthly(day: 1), key: "k")
        let b = try await client.create(recipientID: "r", recipientName: "Mom", amount: .eur(10_000), frequency: .monthly(day: 1), key: "k")
        XCTAssertEqual(a.id, b.id)
        let all = try await client.schedules()
        XCTAssertEqual(all.count, 1)
    }

    func testSkipMovesTheNextRunAndPauseKeepsItOut() async throws {
        let client = StubRecurringClient()
        let s = try await client.create(recipientID: "r", recipientName: "Mom", amount: .eur(5_000), frequency: .monthly(day: 3), key: "k")
        let skipped = try await client.skipNext(id: s.id)
        XCTAssertGreaterThan(skipped.nextRun, s.nextRun)
        let paused = try await client.setPaused(id: s.id, paused: true)
        XCTAssertEqual(paused.status, .paused)
    }

    func testCancelRemovesItAndCannotBeEditedAfter() async throws {
        let client = StubRecurringClient()
        let s = try await client.create(recipientID: "r", recipientName: "Mom", amount: .eur(5_000), frequency: .monthly(day: 3), key: "k")
        try await client.cancel(id: s.id)
        let remaining = try await client.schedules()
        XCTAssertTrue(remaining.isEmpty)
        do { _ = try await client.setPaused(id: s.id, paused: true); XCTFail("should throw") } catch { XCTAssertEqual(error as? RecurringError, .cancelled) }
    }

    @MainActor func testViewModelListsAfterCreate() async {
        let model = RecurringViewModel(client: StubRecurringClient())
        let mom = Recipient(id: "r", rail: StubRecipientsClient.demoRecipients[0].rail, accountReference: "1", displayName: "Mom", resolvedName: "Mom")
        let ok = await model.create(recipient: mom, amount: .eur(10_000), frequency: .monthly(day: 1), key: "k")
        XCTAssertTrue(ok)
        XCTAssertEqual(model.schedules.count, 1)
    }
}
