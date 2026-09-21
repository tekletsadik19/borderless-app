import Foundation

/// How often a standing transfer runs (#26).
public enum RecurringFrequency: Equatable, Hashable, Sendable {
    /// `weekday` follows Calendar: 1 is Sunday.
    case weekly(weekday: Int)
    /// 1...28, so every month has the day.
    case monthly(day: Int)
}

public enum ScheduleStatus: String, Sendable { case active, paused, cancelled }

/// A standing instruction. The rate is not fixed here: it is set when each run
/// happens, so `estimate` is only what the sender was shown at creation.
public struct RecurringSchedule: Equatable, Identifiable, Sendable {
    public let id: String
    public let recipientID: String
    public let recipientName: String
    public let amount: Money
    public let estimate: Money
    public var frequency: RecurringFrequency
    public var status: ScheduleStatus
    public var nextRun: Date
    /// Set by "Skip next": the next run is passed over once.
    public var lastRunFailed: Bool

    public init(id: String, recipientID: String, recipientName: String, amount: Money, estimate: Money, frequency: RecurringFrequency, status: ScheduleStatus = .active, nextRun: Date, lastRunFailed: Bool = false) {
        self.id = id
        self.recipientID = recipientID
        self.recipientName = recipientName
        self.amount = amount
        self.estimate = estimate
        self.frequency = frequency
        self.status = status
        self.nextRun = nextRun
        self.lastRunFailed = lastRunFailed
    }
}

public extension RecurringFrequency {
    /// The first run strictly after `date` (at 09:00 local, a sensible hour for a reminder).
    func nextRun(after date: Date, calendar: Calendar = .current) -> Date {
        var components = DateComponents(hour: 9, minute: 0)
        switch self {
        case .weekly(let weekday): components.weekday = weekday
        case .monthly(let day): components.day = day
        }
        return calendar.nextDate(after: date, matching: components, matchingPolicy: .nextTime) ?? date
    }
}

public enum RecurringError: Error, Equatable, Sendable { case notFound, cancelled }

public protocol RecurringClient: Sendable {
    func schedules() async throws -> [RecurringSchedule]
    /// Idempotent per `key`: a retry never creates a second schedule.
    func create(recipientID: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String) async throws -> RecurringSchedule
    func update(id: String, frequency: RecurringFrequency) async throws -> RecurringSchedule
    func setPaused(id: String, paused: Bool) async throws -> RecurringSchedule
    /// Passes over the next run once, then carries on.
    func skipNext(id: String) async throws -> RecurringSchedule
    /// Stops the schedule. A transfer already in flight is untouched.
    func cancel(id: String) async throws
}

/// Simulated `scheduler` service.
public actor StubRecurringClient: RecurringClient {
    private var items: [RecurringSchedule]
    private var keys: [String: String] = [:]
    private let now: @Sendable () -> Date

    public init(seed: [RecurringSchedule] = [], now: @escaping @Sendable () -> Date = Date.init) {
        items = seed
        self.now = now
    }

    public func schedules() async throws -> [RecurringSchedule] {
        items.filter { $0.status != .cancelled }.sorted { $0.nextRun < $1.nextRun }
    }

    public func create(recipientID: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String) async throws -> RecurringSchedule {
        if let existing = keys[key], let item = items.first(where: { $0.id == existing }) { return item }
        // A stand-in estimate: the real rate is set on each run.
        let estimate = Money.etb(Int64((Double(amount.minorUnits) * (amount.asCurrency ?? .eur).etbRate).rounded()))
        let item = RecurringSchedule(
            id: "rec-\(items.count + 1)-\(key.prefix(6))", recipientID: recipientID, recipientName: recipientName,
            amount: amount, estimate: estimate, frequency: frequency, nextRun: frequency.nextRun(after: now()))
        items.append(item)
        keys[key] = item.id
        return item
    }

    private func index(_ id: String) throws -> Int {
        guard let i = items.firstIndex(where: { $0.id == id }) else { throw RecurringError.notFound }
        guard items[i].status != .cancelled else { throw RecurringError.cancelled }
        return i
    }

    public func update(id: String, frequency: RecurringFrequency) async throws -> RecurringSchedule {
        let i = try index(id)
        items[i].frequency = frequency
        items[i].nextRun = frequency.nextRun(after: now())
        return items[i]
    }

    public func setPaused(id: String, paused: Bool) async throws -> RecurringSchedule {
        let i = try index(id)
        items[i].status = paused ? .paused : .active
        if !paused { items[i].nextRun = items[i].frequency.nextRun(after: now()) }
        return items[i]
    }

    public func skipNext(id: String) async throws -> RecurringSchedule {
        let i = try index(id)
        items[i].nextRun = items[i].frequency.nextRun(after: items[i].nextRun)
        return items[i]
    }

    public func cancel(id: String) async throws {
        let i = try index(id)
        items[i].status = .cancelled
    }
}
