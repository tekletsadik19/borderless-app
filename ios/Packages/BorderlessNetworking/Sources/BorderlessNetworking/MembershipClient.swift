import Foundation

/// Premium (#41): the briefing's first post-launch revenue line —
/// "free transfers, better rates, priority human support" — layered on
/// top of an already-complete free product, the same shape Wise and
/// Revolut use for their paid tiers.
public enum MembershipTier: String, Codable, Sendable, CaseIterable {
    case free, premium
}

public struct Membership: Equatable, Sendable {
    public let tier: MembershipTier
    public let since: Date?

    public init(tier: MembershipTier, since: Date?) {
        self.tier = tier
        self.since = since
    }

    public var isPremium: Bool { tier == .premium }
}

public enum MembershipError: Error, Equatable, Sendable { case network }

public protocol MembershipClient: Sendable {
    func current() async throws -> Membership
    func upgrade() async throws -> Membership
    func cancel() async throws -> Membership
}

/// The membership tier, checked by any client whose pricing depends on it
/// (today: `StubQuotesClient`'s fee waiver). Shared the same way
/// `AccountGate` shares a freeze — one source of truth no matter which
/// stub client reads it.
public actor MembershipGate {
    public private(set) var tier: MembershipTier
    public private(set) var since: Date?

    public init(tier: MembershipTier = .free) {
        self.tier = tier
        since = tier == .premium ? .now : nil
    }

    public func set(_ tier: MembershipTier, at date: Date = .now) {
        self.tier = tier
        since = tier == .premium ? date : nil
    }

    public var isPremium: Bool { tier == .premium }
    public var membership: Membership { Membership(tier: tier, since: since) }
}

public actor StubMembershipClient: MembershipClient {
    private let gate: MembershipGate
    private let latency: Duration

    public init(gate: MembershipGate = MembershipGate(), latency: Duration = .milliseconds(300)) {
        self.gate = gate
        self.latency = latency
    }

    public func current() async throws -> Membership {
        try await Task.sleep(for: latency)
        return await gate.membership
    }

    public func upgrade() async throws -> Membership {
        try await Task.sleep(for: latency)
        await gate.set(.premium)
        return await gate.membership
    }

    public func cancel() async throws -> Membership {
        try await Task.sleep(for: latency)
        await gate.set(.free)
        return await gate.membership
    }
}
