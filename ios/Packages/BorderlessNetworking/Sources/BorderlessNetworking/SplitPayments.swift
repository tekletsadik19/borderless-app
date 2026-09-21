import Foundation

/// Pure arithmetic for splitting one amount across people (#27).
public enum SplitCalculator {
    /// Divides `total` by `weights` so the parts always add up to it exactly.
    /// Rounding leftovers go to the largest fractional remainders.
    public static func divide(total: Int64, weights: [Int]) -> [Int64] {
        let sum = weights.reduce(0, +)
        guard sum > 0, total > 0 else { return weights.map { _ in 0 } }
        let exact = weights.map { Double(total) * Double($0) / Double(sum) }
        var parts = exact.map { Int64($0.rounded(.down)) }
        var left = total - parts.reduce(0, +)
        let order = exact.indices.sorted { (exact[$0] - Double(parts[$0])) > (exact[$1] - Double(parts[$1])) }
        for index in order where left > 0 {
            parts[index] += 1
            left -= 1
        }
        return parts
    }
}

/// One person's part of a split, priced on its own.
public struct SplitShare: Equatable, Identifiable, Sendable {
    public let recipientID: String
    public let recipientName: String
    public let send: Money
    public let fee: Money
    public let receive: Money
    public var id: String { recipientID }

    public init(recipientID: String, recipientName: String, send: Money) {
        self.recipientID = recipientID
        self.recipientName = recipientName
        self.send = send
        let priced = StubQuotesClient.compute(send: send)
        fee = priced.fee
        receive = priced.receive
    }
}

/// Everything the sender reviews before one confirmation covers all shares.
public struct SplitPlan: Equatable, Sendable {
    public let total: Money
    public let shares: [SplitShare]

    public init(total: Money, shares: [SplitShare]) {
        self.total = total
        self.shares = shares
    }

    /// Shares always add up to the amount sent.
    public var isBalanced: Bool { shares.reduce(0) { $0 + $1.send.minorUnits } == total.minorUnits }
    public var totalFee: Money { Money(minorUnits: shares.reduce(0) { $0 + $1.fee.minorUnits }, currency: total.currency) }
    public var totalReceive: Money { .etb(shares.reduce(0) { $0 + $1.receive.minorUnits }) }
    public var hasEnoughPeople: Bool { shares.count >= 2 }
    /// The smallest share the quote service accepts.
    public var allAboveMinimum: Bool {
        shares.allSatisfy { $0.send.minorUnits >= StubQuotesClient.minimum(for: total.currency) }
    }
    public var canConfirm: Bool { isBalanced && hasEnoughPeople && allAboveMinimum }

    /// Even weights, by value or by percent, always summing to `total`.
    public static func make(total: Money, people: [(id: String, name: String)], weights: [Int]) -> SplitPlan {
        let parts = SplitCalculator.divide(total: total.minorUnits, weights: weights)
        let shares = zip(people, parts).map { SplitShare(recipientID: $0.id, recipientName: $0.name, send: Money(minorUnits: $1, currency: total.currency)) }
        return SplitPlan(total: total, shares: shares)
    }
}

public struct SplitShareResult: Equatable, Identifiable, Sendable {
    public let share: SplitShare
    /// `.completed` or `.refunded`.
    public let status: TransferStatus
    public var id: String { share.id }
}

public struct SplitOutcome: Equatable, Sendable {
    public let id: String
    public let results: [SplitShareResult]
    /// What goes back to the sender: only the shares that failed.
    public var refunded: Money {
        let currency = results.first?.share.send.currency ?? "EUR"
        return Money(minorUnits: results.filter { $0.status == .refunded }.reduce(0) { $0 + $1.share.send.minorUnits }, currency: currency)
    }
    public var failedCount: Int { results.filter { $0.status == .refunded }.count }
}

public enum SplitError: Error, Equatable, Sendable { case unbalanced, accountFrozen, network }

public protocol SplitClient: Sendable {
    /// One quote and lock for all shares; idempotent per `key`.
    func send(_ plan: SplitPlan, key: String) async throws -> SplitOutcome
}

/// Simulated split: every share is paid out independently, and `failing`
/// names recipients whose payout is rejected so the partial-failure path can be shown.
public actor StubSplitClient: SplitClient {
    private let failing: Set<String>
    private let gate: AccountGate
    private var done: [String: SplitOutcome] = [:]

    public init(failing: Set<String> = [], gate: AccountGate = AccountGate()) {
        self.failing = failing
        self.gate = gate
    }

    public func send(_ plan: SplitPlan, key: String) async throws -> SplitOutcome {
        if let existing = done[key] { return existing }
        guard plan.isBalanced else { throw SplitError.unbalanced }
        if await gate.isFrozen { throw SplitError.accountFrozen }
        try await Task.sleep(for: .milliseconds(900))
        let results = plan.shares.map { SplitShareResult(share: $0, status: failing.contains($0.recipientID) ? .refunded : .completed) }
        let outcome = SplitOutcome(id: "split-\(key.prefix(8))", results: results)
        done[key] = outcome
        return outcome
    }
}
