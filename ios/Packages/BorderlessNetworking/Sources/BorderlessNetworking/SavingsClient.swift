import Foundation

// MARK: - Models

/// Which way money moved between the wallet and Savings.
public enum SavingsDirection: Equatable, Sendable {
    /// Wallet to Savings.
    case deposited
    /// Savings back to the wallet.
    case withdrawn
}

/// One day's yield, credited to the Savings balance.
public struct YieldCredit: Equatable, Identifiable, Sendable {
    /// `YYYY-MM-DD`, UTC: also the identity, since there is one credit a day.
    public let day: String
    public let amount: Money
    public var id: String { day }

    public init(day: String, amount: Money) {
        self.day = day
        self.amount = amount
    }

    /// The credit's day as a date, for display.
    public var date: Date? {
        let formatter = DateFormatter()
        formatter.calendar = Calendar(identifier: .gregorian)
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone(identifier: "UTC")
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter.date(from: day)
    }
}

/// What the Savings screen shows. The rate is a variable quote, never a
/// promise: always show it as variable and as of `rateAsOf`.
public struct SavingsOverview: Equatable, Sendable {
    public let balance: Money
    /// Annual rate in basis points (300 is 3.00%). Meaningless when `rateAsOf` is nil.
    public let annualBasisPoints: Int
    /// When the partner quoted the rate; nil when the rate is unavailable right now.
    public let rateAsOf: Date?
    public let earnedThisMonth: Money
    /// Newest first.
    public let recentCredits: [YieldCredit]
    public let yieldEnabled: Bool

    public init(balance: Money, annualBasisPoints: Int, rateAsOf: Date?, earnedThisMonth: Money,
                recentCredits: [YieldCredit], yieldEnabled: Bool = true) {
        self.balance = balance
        self.annualBasisPoints = annualBasisPoints
        self.rateAsOf = rateAsOf
        self.earnedThisMonth = earnedThisMonth
        self.recentCredits = recentCredits
        self.yieldEnabled = yieldEnabled
    }

    public var rateAvailable: Bool { rateAsOf != nil }

    /// 3.00 for 300 basis points. For display only; never do arithmetic on it.
    public var ratePercent: Decimal { Decimal(annualBasisPoints) / 100 }
}

/// Why a move did not happen. Money is unchanged in every case.
public enum SavingsFailure: Equatable, Sendable {
    case insufficientFunds
    /// The yield partner is unreachable; trying again later is safe.
    case partnerUnavailable
    case declined
    /// The account is on hold.
    case frozen
    case other
}

/// The outcome of a move. `failure == nil` means it settled.
public struct SavingsMoveResult: Equatable, Sendable {
    /// The Savings balance after the move (unchanged if it failed).
    public let balance: Money
    public let failure: SavingsFailure?

    public init(balance: Money, failure: SavingsFailure? = nil) {
        self.balance = balance
        self.failure = failure
    }

    public var settled: Bool { failure == nil }
}

public enum SavingsError: Error, Equatable, Sendable { case network, invalidAmount }

// MARK: - Protocol

/// Savings, in euro. Moves are idempotent per `key`: a retry with the same
/// key after a dropped connection never moves money twice.
public protocol SavingsClient: Sendable {
    func overview() async throws -> SavingsOverview
    /// Moves `money` from the wallet into Savings. The caller takes it out of the wallet first.
    func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult
    /// Moves `money` from Savings back out. The caller puts it into the wallet after.
    func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult
}

// MARK: - Stub

/// Simulated Savings: a variable rate, a few days of yield, balance kept in
/// memory. Never real money.
public actor StubSavingsClient: SavingsClient {
    public static let demoRateBasisPoints = 300

    private var balance: Int64
    private var credits: [YieldCredit]
    private var settled: [String: SavingsMoveResult] = [:]
    private let latency: Duration
    private let gate: AccountGate

    public init(balance: Int64 = 0, credits: [YieldCredit] = [], latency: Duration = .milliseconds(300), gate: AccountGate = AccountGate()) {
        self.balance = balance
        self.credits = credits
        self.latency = latency
        self.gate = gate
    }

    /// A lived-in saver: a balance that has been earning for a few days.
    public static func demo(latency: Duration = .milliseconds(300), gate: AccountGate = AccountGate(), now: Date = .now) -> StubSavingsClient {
        let balance: Int64 = 50_000
        let daily = balance * Int64(demoRateBasisPoints) / 10_000 / 365
        let credits = (1...4).map { offset in
            YieldCredit(day: day(offsetFromToday: -offset, now: now), amount: .eur(daily))
        }
        return StubSavingsClient(balance: balance, credits: credits, latency: latency, gate: gate)
    }

    private static func day(offsetFromToday offset: Int, now: Date) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC") ?? .gmt
        let date = calendar.date(byAdding: .day, value: offset, to: now) ?? now
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    private func wait() async throws { if latency > .zero { try await Task.sleep(for: latency) } }

    public func overview() async throws -> SavingsOverview {
        try await wait()
        return SavingsOverview(
            balance: .eur(balance), annualBasisPoints: Self.demoRateBasisPoints, rateAsOf: .now,
            earnedThisMonth: .eur(credits.reduce(0) { $0 + $1.amount.minorUnits }), recentCredits: credits
        )
    }

    public func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult {
        try await wait()
        guard money.minorUnits > 0, money.currency == "EUR" else { throw SavingsError.invalidAmount }
        if let previous = settled[key] { return previous }
        if await gate.isFrozen { return SavingsMoveResult(balance: .eur(balance), failure: .frozen) }
        balance += money.minorUnits
        let result = SavingsMoveResult(balance: .eur(balance))
        settled[key] = result
        return result
    }

    public func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult {
        try await wait()
        guard money.minorUnits > 0, money.currency == "EUR" else { throw SavingsError.invalidAmount }
        if let previous = settled[key] { return previous }
        if await gate.isFrozen { return SavingsMoveResult(balance: .eur(balance), failure: .frozen) }
        guard balance >= money.minorUnits else { return SavingsMoveResult(balance: .eur(balance), failure: .insufficientFunds) }
        balance -= money.minorUnits
        let result = SavingsMoveResult(balance: .eur(balance))
        settled[key] = result
        return result
    }
}
