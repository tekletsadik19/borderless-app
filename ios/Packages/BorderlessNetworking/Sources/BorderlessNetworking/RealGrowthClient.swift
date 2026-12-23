import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `growth.v1.GrowthService`: the sender's code, who joined with it and what was earned. The
/// server decides every reward. It sends no invite link, friend names or terms text, so the link is a placeholder
/// for the share sheet (the message carries the code) and the rules are the product's plain wording.
public actor RealGrowthClient: GrowthClient {
    private nonisolated let client: any Borderless_Growth_V1_GrowthServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Growth_V1_GrowthServiceClient(client: client)
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw GrowthError.network }
    }

    public func inviteInfo() async throws -> InviteInfo {
        let code = try unwrap(await client.getReferralCode(request: Borderless_Growth_V1_GetReferralCodeRequest(), headers: try await headers())).code
        return InviteInfo(code: code, link: URL(string: "https://borderless.example/invite/\(code)")!, message: "Join me on Borderless to send money home. Use my code \(code).")
    }

    public func invites() async throws -> [Invite] {
        let summary = try await summary()
        return summary.referrals.enumerated().map { index, referral in
            Invite(id: referral.referralID, displayName: "Friend \(index + 1)", state: referral.status == .rewarded ? .firstTransferDone : .signedUp)
        }
    }

    public func rewards() async throws -> RewardsSummary {
        let summary = try await summary()
        let earned = summary.referrals.filter { $0.status == .rewarded }.map {
            RewardEntry(id: $0.referralID, title: "Friend's first transfer", amount: Money(minorUnits: $0.reward.minorUnits, currency: $0.reward.currencyCode.isEmpty ? "EUR" : $0.reward.currencyCode))
        }
        return RewardsSummary(
            balance: Money(minorUnits: summary.earned.minorUnits, currency: summary.earned.currencyCode.isEmpty ? "EUR" : summary.earned.currencyCode),
            earned: earned, qualifiedInvites: earned.count, invitesForNextReward: 0,
            redeemSteps: ["Your reward is added to your balance by Borderless once your friend's first transfer is complete."])
    }

    public func rules() async throws -> RewardRules {
        RewardRules(summary: "Rewards are granted by Borderless, not calculated in the app.", points: [
            "A reward is granted after your friend completes their first transfer.",
            "Signing up alone does not earn a reward.",
            "You can see every reward you have earned in Rewards.",
        ])
    }

    private func summary() async throws -> Borderless_Growth_V1_GetReferralSummaryResponse {
        try unwrap(await client.getReferralSummary(request: Borderless_Growth_V1_GetReferralSummaryRequest(), headers: try await headers()))
    }

    private func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        guard let message = response.message else { throw GrowthError.network }
        return message
    }
}
