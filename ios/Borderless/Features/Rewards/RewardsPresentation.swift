import BorderlessNetworking
import SwiftUI

/// Pure display logic for the growth screens. Nothing here grants or
/// calculates a reward; it only shapes what the backend returned.
enum RewardsPresentation {
    static func statusText(_ state: InviteState) -> LocalizedStringKey {
        switch state {
        case .invited: "Invited"
        case .signedUp: "Signed up"
        case .firstTransferDone: "First transfer done"
        }
    }

    /// 0...1 progress toward the next reward.
    static func progress(_ summary: RewardsSummary) -> Double {
        guard summary.invitesForNextReward > 0 else { return 0 }
        return min(1, max(0, Double(summary.qualifiedInvites) / Double(summary.invitesForNextReward)))
    }

    static func remaining(_ summary: RewardsSummary) -> Int {
        max(0, summary.invitesForNextReward - summary.qualifiedInvites)
    }

    /// Entries are shown only when the feature flag is on.
    static func showsEntries(_ flags: FeatureFlags) -> Bool { flags.referral }

    /// Copy-only holiday nudge, reusing the campaign concept.
    static func nudge(_ campaign: HomeCampaign?) -> LocalizedStringKey? {
        campaign == nil ? nil : "Sending home for the holiday? Invite family and friends too."
    }
}
