import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Split a send (#27): one amount, several people, one confirmation.
struct SplitView: View {
    @State var model: SplitViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            switch model.phase {
            case .setup: setup
            case .review: review
            case .sending: sending
            case .done(let outcome): done(outcome)
            case .failed: failed
            }
        }
        .animation(.easeInOut(duration: 0.2), value: model.phase)
        .task { await model.load() }
    }

    // MARK: 1. Setup

    private var setup: some View {
        ServicePage(title: "Split a send", subtitle: "Send one amount to more than one person. Each gets their own share.", onBack: { dismiss() }) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                ServiceAmountField(prefix: "€", prompt: "0", text: Binding(get: { model.totalText }, set: model.setTotal))
                Text("Total in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }

            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("Who").bFont(.headline).foregroundStyle(BColor.textPrimary)
                if model.recipients.isEmpty {
                    ServiceEmpty(icon: .users, title: "No recipients yet", message: "Add the people you send to, then split between them.")
                } else {
                    ServiceGroup {
                        ForEach(model.recipients) { person in
                            personRow(person)
                            if person.id != model.recipients.last?.id { ServiceDivider() }
                        }
                    }
                }
            }

            if model.selected.count >= 2 {
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    HStack(spacing: BSpacing.xs) {
                        ServiceChip(title: "Percent", selected: model.mode == .percent) { model.setMode(.percent) }
                        ServiceChip(title: "Amount", selected: model.mode == .amount) { model.setMode(.amount) }
                        Spacer(minLength: 0)
                    }
                    leftToAssign
                }
            }
        } footer: {
            VStack(spacing: BSpacing.xs) {
                if model.selected.count < 2 {
                    Text("Choose at least two people.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                PrimaryButton("Review split", action: model.review).disabled(!model.canReview)
            }
        }
    }

    private func personRow(_ person: Recipient) -> some View {
        let isOn = model.selected.contains(person.id)
        return HStack(spacing: BSpacing.sm) {
            Button { model.toggle(person) } label: {
                HStack(spacing: BSpacing.sm) {
                    ServiceTile(text: ActivityFormat.initials(person.displayName))
                    Text(verbatim: person.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    Spacer(minLength: 0)
                    if !isOn { SelectionMark(selected: false) }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain).accessibilityAddTraits(isOn ? .isSelected : [])
            if isOn {
                HStack(spacing: 4) {
                    TextField("0", text: Binding(get: { String(model.entries[person.id] ?? 0) }, set: { model.setEntry(person.id, $0) }))
                        .keyboardType(.numberPad).multilineTextAlignment(.trailing).bFont(.headline).monospacedDigit()
                        .frame(width: 56)
                    Text(verbatim: model.mode == .percent ? "%" : "€").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                .padding(.horizontal, BSpacing.sm).frame(height: 40)
                .background(BColor.background, in: RoundedRectangle(cornerRadius: BRadius.sm))
            }
        }
        .padding(.horizontal, BSpacing.sm).frame(minHeight: 68)
    }

    private var leftToAssign: some View {
        let left = model.leftToAssign
        let unit = model.mode == .percent ? "%" : "€"
        return Group {
            if left == 0 {
                Label { Text("All assigned") } icon: { Ph(.check, .bold, size: 12) }
                    .foregroundStyle(BColor.success)
            } else if left > 0 {
                Label { Text("\(left)\(unit) left to assign") } icon: { Ph(.clock, .fill, size: 12) }
                    .foregroundStyle(BColor.textPrimary)
            } else {
                Label { Text("\(-left)\(unit) too much") } icon: { Ph(.warningCircle, .bold, size: 12) }
                    .foregroundStyle(BColor.danger)
            }
        }
        .bFont(.callout, weight: .semibold)
    }

    // MARK: 2. Review

    private var review: some View {
        let plan = model.plan
        let enough = model.balance >= plan.total.minorUnits
        return ServicePage(title: "Review", subtitle: "One rate is locked for every share. If one payout fails, only that share comes back to you.", backIcon: .caretLeft, onBack: model.back) {
            ServiceGroup {
                ForEach(plan.shares) { share in
                    HStack(spacing: BSpacing.sm) {
                        ServiceTile(text: ActivityFormat.initials(share.recipientName))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: share.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                            Text("You send \(share.send.formatted(in: locale)) · fee \(share.fee.formatted(in: locale))")
                                .bFont(.caption).foregroundStyle(BColor.textSecondary).lineLimit(1)
                        }
                        Spacer(minLength: BSpacing.xs)
                        Text(verbatim: share.receive.formatted(in: locale)).bFont(.headline).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    }
                    .padding(.horizontal, BSpacing.sm).frame(minHeight: 68)
                    .accessibilityElement(children: .combine)
                    if share.id != plan.shares.last?.id { ServiceDivider() }
                }
            }
            VStack(spacing: BSpacing.sm) {
                SummaryLine(title: "You send", value: plan.total.formatted(in: locale))
                SummaryLine(title: "Total fees", value: plan.totalFee.formatted(in: locale))
                Divider().overlay(BColor.separator)
                SummaryLine(title: "They receive", value: plan.totalReceive.formatted(in: locale), emphasized: true)
                SummaryLine(title: "Paid from", value: enough ? String(localized: "Your euro balance", locale: locale) : String(localized: "Your euro balance (not enough)", locale: locale),
                            tint: enough ? nil : BColor.danger)
            }
            .cardStyle()
        } footer: {
            PrimaryButton("Send to \(plan.shares.count) people") { Task { await model.confirm() } }
                .disabled(!enough)
        }
    }

    // MARK: Sending

    private var sending: some View {
        VStack(spacing: BSpacing.md) {
            ProgressView().controlSize(.large)
            Text("Sending…").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Please stay on this screen.").bFont(.callout).foregroundStyle(BColor.textSecondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(BColor.background.ignoresSafeArea())
    }

    // MARK: Result

    private func done(_ outcome: SplitOutcome) -> some View {
        let allSent = outcome.failedCount == 0
        return ServicePage(
            title: allSent ? "All sent" : "\(outcome.results.count - outcome.failedCount) of \(outcome.results.count) sent",
            subtitle: allSent ? "Everyone's share is on its way." : "\(outcome.refunded.formatted(in: locale)) was returned to your balance for the share that didn't go through. The rest is on its way.",
            onBack: { dismiss() }
        ) {
            if allSent { HStack { Spacer(); SuccessBadge(size: 72); Spacer() }.padding(.vertical, BSpacing.xs) }
            ServiceGroup {
                ForEach(outcome.results) { result in
                    HStack(spacing: BSpacing.sm) {
                        ServiceTile(text: ActivityFormat.initials(result.share.recipientName))
                        Text(verbatim: result.share.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Spacer(minLength: BSpacing.xs)
                        StatusPill(status: result.status)
                    }
                    .padding(.horizontal, BSpacing.sm).frame(minHeight: 68)
                    .accessibilityElement(children: .combine)
                    if result.id != outcome.results.last?.id { ServiceDivider() }
                }
            }
        } footer: {
            PrimaryButton("Done") { dismiss() }
        }
    }

    private var failed: some View {
        ServicePage(title: "Nothing was sent", subtitle: "Something went wrong before any money left. Your balance is unchanged.", backIcon: .caretLeft, onBack: model.back) {
            ServiceEmpty(icon: .warningCircle, title: "Your money is safe", message: "Nothing left your balance.")
        } footer: {
            PrimaryButton("Back", action: model.back)
        }
    }
}
