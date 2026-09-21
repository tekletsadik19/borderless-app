import BorderlessNetworking
import BorderlessUI
import SwiftUI

private struct RewardsFrame<Content: View>: View {
    let title: LocalizedStringKey
    let model: RewardsViewModel
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                HStack {
                    Text(title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary).accessibilityAddTraits(.isHeader)
                    Spacer()
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar)
                            .background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
                switch model.phase {
                case .loading: ProgressView().frame(maxWidth: .infinity).padding(.top, BSpacing.xl)
                case .failed:
                    VStack(spacing: BSpacing.sm) {
                        Text("We couldn't load this. Check your connection and try again.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        Button("Try again") { Task { await model.load() } }
                    }
                case .loaded: content
                }
            }
            .padding(BSpacing.lg)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .task { if model.phase == .loading, model.info == nil { await model.load() } }
    }
}

private struct RulesCard: View {
    let rules: RewardRules
    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("How rewards work").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text(verbatim: rules.summary).bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
            ForEach(rules.points, id: \.self) { point in
                HStack(alignment: .top, spacing: BSpacing.xs) {
                    Ph(.check, .bold, size: 14).foregroundStyle(BColor.success).padding(.top, 3)
                    Text(verbatim: point).bFont(.callout).foregroundStyle(BColor.textPrimary).fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardStyle()
        .accessibilityElement(children: .combine)
    }
}

struct InviteFriendsView: View {
    let model: RewardsViewModel
    var campaign: HomeCampaign? = HomeCampaign.upcoming()

    var body: some View {
        RewardsFrame(title: "Invite friends", model: model) {
            if let nudge = RewardsPresentation.nudge(campaign) {
                Text(nudge).bFont(.callout).foregroundStyle(BColor.textPrimary).cardStyle()
            }
            // Terms come first, before the share button.
            if let rules = model.rules { RulesCard(rules: rules) }
            if let info = model.info {
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("Your invite code").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    Text(verbatim: info.code).bFont(.title).monospacedDigit().foregroundStyle(BColor.textPrimary).textSelection(.enabled)
                    ShareLink(item: info.link, message: Text(verbatim: info.message)) {
                        HStack(spacing: BSpacing.xs) {
                            Ph(.paperPlaneTilt, .fill, size: 18)
                            Text("Share invite").bFont(.headline)
                        }
                        .foregroundStyle(BColor.onInk)
                        .frame(maxWidth: .infinity, minHeight: BSize.button)
                        .background(BColor.ink, in: Capsule())
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .cardStyle()
            }
            SettingsGroup(title: "Your invites") {
                if model.invites.isEmpty {
                    Text("No invites yet.").bFont(.callout).foregroundStyle(BColor.textSecondary).padding(BSpacing.sm)
                }
                ForEach(model.invites) { invite in
                    HStack {
                        Text(verbatim: invite.displayName).bFont(.body).foregroundStyle(BColor.textPrimary)
                        Spacer(minLength: BSpacing.sm)
                        Text(RewardsPresentation.statusText(invite.state)).bFont(.caption).fontWeight(.semibold)
                            .foregroundStyle(invite.state == .firstTransferDone ? BColor.success : BColor.textSecondary)
                            .multilineTextAlignment(.trailing)
                    }
                    .padding(BSpacing.sm)
                    .frame(minHeight: 52)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }
}

struct RewardsView: View {
    let model: RewardsViewModel

    var body: some View {
        RewardsFrame(title: "Rewards", model: model) {
            if let rules = model.rules { RulesCard(rules: rules) }
            if let summary = model.summary {
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("Rewards balance").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    Text(verbatim: summary.balance.formatted(in: .current)).bFont(.title).foregroundStyle(BColor.textPrimary)
                    ProgressView(value: RewardsPresentation.progress(summary)).tint(BColor.success)
                    Text("\(RewardsPresentation.remaining(summary)) more friends to your next reward")
                        .bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .cardStyle()
                SettingsGroup(title: "Earned") {
                    if summary.earned.isEmpty {
                        Text("Nothing earned yet.").bFont(.callout).foregroundStyle(BColor.textSecondary).padding(BSpacing.sm)
                    }
                    ForEach(summary.earned) { entry in
                        HStack(alignment: .top) {
                            Text(verbatim: entry.title).bFont(.body).foregroundStyle(BColor.textPrimary)
                            Spacer(minLength: BSpacing.sm)
                            Text(verbatim: entry.amount.formatted(in: .current)).bFont(.callout).foregroundStyle(BColor.success)
                        }
                        .padding(BSpacing.sm)
                        .accessibilityElement(children: .combine)
                    }
                }
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("How to redeem").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    ForEach(summary.redeemSteps, id: \.self) { step in
                        Text(verbatim: step).bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .cardStyle()
            }
        }
    }
}
