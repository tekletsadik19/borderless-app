import Foundation

/// Where an invited friend is. Mirrors `growth.v1.InviteState`.
public enum InviteState: String, Equatable, Sendable, CaseIterable {
    case invited, signedUp, firstTransferDone
}

public struct Invite: Equatable, Identifiable, Sendable {
    public let id: String
    public let displayName: String
    public let state: InviteState
    public init(id: String, displayName: String, state: InviteState) {
        self.id = id
        self.displayName = displayName
        self.state = state
    }
}

public struct InviteInfo: Equatable, Sendable {
    public let code: String
    public let link: URL
    /// Message prefilled in the share sheet.
    public let message: String
    public init(code: String, link: URL, message: String) {
        self.code = code
        self.link = link
        self.message = message
    }
}

/// One reward the `growth` service has granted. The device never computes these.
public struct RewardEntry: Equatable, Identifiable, Sendable {
    public let id: String
    public let title: String
    public let amount: Money
    public init(id: String, title: String, amount: Money) {
        self.id = id
        self.title = title
        self.amount = amount
    }
}

/// Backend-owned reward state: the app only displays it.
public struct RewardsSummary: Equatable, Sendable {
    public let balance: Money
    public let earned: [RewardEntry]
    /// Friends who completed a first transfer, and how many the next reward needs.
    public let qualifiedInvites: Int
    public let invitesForNextReward: Int
    public let redeemSteps: [String]
    public init(balance: Money, earned: [RewardEntry], qualifiedInvites: Int, invitesForNextReward: Int, redeemSteps: [String]) {
        self.balance = balance
        self.earned = earned
        self.qualifiedInvites = qualifiedInvites
        self.invitesForNextReward = invitesForNextReward
        self.redeemSteps = redeemSteps
    }
}

public struct RewardRules: Equatable, Sendable {
    public let summary: String
    public let points: [String]
    public init(summary: String, points: [String]) {
        self.summary = summary
        self.points = points
    }
}

public enum GrowthError: Error, Equatable, Sendable { case network }

/// Mirrors the `growth` service. Rewards are granted server-side.
public protocol GrowthClient: Sendable {
    func inviteInfo() async throws -> InviteInfo
    func invites() async throws -> [Invite]
    func rewards() async throws -> RewardsSummary
    func rules() async throws -> RewardRules
}

/// Deterministic, clearly simulated. Amounts are placeholders, not product terms.
public struct StubGrowthClient: GrowthClient {
    public var latency: Duration
    public init(latency: Duration = .milliseconds(300)) { self.latency = latency }

    private func wait() async throws { if latency > .zero { try await Task.sleep(for: latency) } }

    public func inviteInfo() async throws -> InviteInfo {
        try await wait()
        return InviteInfo(
            code: "DEMO-4821",
            link: URL(string: "https://borderless.example/invite/DEMO-4821")!,
            message: "Join me on Borderless to send money home. Use my code DEMO-4821."
        )
    }

    public func invites() async throws -> [Invite] {
        try await wait()
        return [
            Invite(id: "i1", displayName: "Selam", state: .firstTransferDone),
            Invite(id: "i2", displayName: "Dawit", state: .signedUp),
            Invite(id: "i3", displayName: "Marta", state: .invited),
        ]
    }

    public func rewards() async throws -> RewardsSummary {
        try await wait()
        return RewardsSummary(
            balance: .eur(500),
            earned: [RewardEntry(id: "r1", title: "Friend's first transfer (simulated)", amount: .eur(500))],
            qualifiedInvites: 1,
            invitesForNextReward: 3,
            redeemSteps: [
                "Open Rewards and check your balance.",
                "Your balance is applied to your next transfer fee automatically.",
            ]
        )
    }

    public func rules() async throws -> RewardRules {
        try await wait()
        return RewardRules(
            summary: "Simulated placeholder terms. The real terms come from the Borderless growth service.",
            points: [
                "A reward is granted after your friend completes their first transfer.",
                "Signing up alone does not earn a reward.",
                "Rewards are granted by Borderless, not calculated in the app.",
                "You can see every reward you have earned in Rewards.",
            ]
        )
    }
}
