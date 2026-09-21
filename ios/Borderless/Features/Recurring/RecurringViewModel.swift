import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class RecurringViewModel {
    private(set) var schedules: [RecurringSchedule] = []
    private(set) var isLoading = false
    private(set) var failed = false
    private let client: any RecurringClient

    init(client: any RecurringClient = StubRecurringClient()) { self.client = client }

    func load() async {
        isLoading = true
        defer { isLoading = false }
        do { schedules = try await client.schedules(); failed = false } catch { failed = true }
    }

    /// `key` makes a double tap on Save create one schedule, not two.
    func create(recipient: Recipient, amount: Money, frequency: RecurringFrequency, key: String) async -> Bool {
        do {
            _ = try await client.create(recipientID: recipient.id, recipientName: recipient.displayName, amount: amount, frequency: frequency, key: key)
            await load()
            return true
        } catch { return false }
    }

    func update(_ schedule: RecurringSchedule, frequency: RecurringFrequency) async { await run { try await self.client.update(id: schedule.id, frequency: frequency) } }
    func setPaused(_ schedule: RecurringSchedule, _ paused: Bool) async { await run { try await self.client.setPaused(id: schedule.id, paused: paused) } }
    func skipNext(_ schedule: RecurringSchedule) async { await run { try await self.client.skipNext(id: schedule.id) } }

    func cancel(_ schedule: RecurringSchedule) async {
        do { try await client.cancel(id: schedule.id); await load() } catch { failed = true }
    }

    private func run(_ work: () async throws -> RecurringSchedule) async {
        do { _ = try await work(); await load() } catch { failed = true }
    }
}

enum RecurringFormat {
    static func title(_ frequency: RecurringFrequency, locale: Locale, calendar: Calendar = .current) -> String {
        switch frequency {
        case .weekly(let weekday):
            let name = calendar.weekdaySymbols[(weekday - 1) % 7]
            return String(localized: "Every \(name)", locale: locale)
        case .monthly(let day):
            return String(localized: "Monthly on the \(day.formatted(.number.locale(locale)))", locale: locale)
        }
    }
}
