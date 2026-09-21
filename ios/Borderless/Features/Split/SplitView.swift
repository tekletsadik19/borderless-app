import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Split a send (#27): one amount, several people, one confirmation.
struct SplitView: View {
    @State var model: SplitViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                HStack {
                    ScreenHeading("Split a send")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                switch model.phase {
                case .setup: setup
                case .review: review
                case .sending: ProgressView().controlSize(.large).frame(maxWidth: .infinity, minHeight: 240)
                case .done(let outcome): done(outcome)
                case .failed: failed
                }
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
        .task { await model.load() }
    }

    // MARK: Setup

    private var setup: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Send one amount to more than one person. Each gets their own share.").bFont(.body).foregroundStyle(BColor.textSecondary)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Total in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
                TextField("300", text: Binding(get: { model.totalText }, set: model.setTotal)).keyboardType(.numberPad)
                    .bFont(.title).monospacedDigit()
                    .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            Text("Who").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
            ForEach(model.recipients) { person in personRow(person) }
            Picker("Split by", selection: Binding(get: { model.mode }, set: model.setMode)) {
                Text("Percent").tag(SplitViewModel.Mode.percent)
                Text("Amount").tag(SplitViewModel.Mode.amount)
            }
            .pickerStyle(.segmented)
            if model.selected.count >= 2 {
                leftToAssign
            } else {
                Text("Choose at least two people.").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            PrimaryButton("Review split", action: model.review).disabled(!model.canReview)
        }
    }

    private func personRow(_ person: Recipient) -> some View {
        let isOn = model.selected.contains(person.id)
        return HStack(spacing: BSpacing.sm) {
            Button { model.toggle(person) } label: {
                HStack(spacing: BSpacing.sm) {
                    Ph(isOn ? .checkCircle : .plus, isOn ? .fill : .bold, size: 22)
                        .foregroundStyle(isOn ? BColor.success : BColor.textSecondary).frame(width: 32)
                    Text(verbatim: person.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Spacer(minLength: 0)
                }
                .frame(minHeight: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain).accessibilityAddTraits(isOn ? .isSelected : [])
            if isOn {
                TextField("0", text: Binding(get: { String(model.entries[person.id] ?? 0) }, set: { model.setEntry(person.id, $0) }))
                    .keyboardType(.numberPad).multilineTextAlignment(.trailing).bFont(.headline).monospacedDigit()
                    .frame(width: 72, height: 44).background(BColor.background, in: RoundedRectangle(cornerRadius: BRadius.sm))
                Text(verbatim: model.mode == .percent ? "%" : "€").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
        }
        .padding(.horizontal, BSpacing.sm)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    private var leftToAssign: some View {
        let left = model.leftToAssign
        let unit = model.mode == .percent ? "%" : "€"
        return Group {
            if left == 0 {
                Label { Text("All assigned") } icon: { Ph(.check, .bold, size: 14) }.foregroundStyle(BColor.success)
            } else if left > 0 {
                Text("\(left)\(unit) left to assign").foregroundStyle(BColor.textPrimary)
            } else {
                Text("\(-left)\(unit) too much").foregroundStyle(BColor.danger)
            }
        }
        .bFont(.callout)
    }

    // MARK: Review

    private var review: some View {
        let plan = model.plan
        return VStack(alignment: .leading, spacing: BSpacing.md) {
            ForEach(plan.shares) { share in
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    HStack {
                        Text(verbatim: share.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Spacer()
                        Text(verbatim: share.receive.formatted(in: locale)).bFont(.headline).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    }
                    Text("You send \(share.send.formatted(in: locale)). Fee \(share.fee.formatted(in: locale)).")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                .cardStyle().accessibilityElement(children: .combine)
            }
            VStack(spacing: BSpacing.sm) {
                SummaryLine(title: "You send", value: plan.total.formatted(in: locale))
                SummaryLine(title: "Total fees", value: plan.totalFee.formatted(in: locale))
                SummaryLine(title: "They receive", value: plan.totalReceive.formatted(in: locale), emphasized: true)
                SummaryLine(title: "Paid from", value: model.balance >= plan.total.minorUnits ? String(localized: "Your euro balance", locale: locale) : String(localized: "Your euro balance (not enough)", locale: locale))
            }
            .cardStyle()
            Text("One rate is locked for every share. If one payout fails, only that share comes back to you.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary)
            PrimaryButton("Send to \(plan.shares.count) people") { Task { await model.confirm() } }
                .disabled(model.balance < plan.total.minorUnits)
            PrimaryButton("Back", style: .outline, action: model.back)
        }
    }

    // MARK: Result

    private func done(_ outcome: SplitOutcome) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text(outcome.failedCount == 0 ? "All sent" : "\(outcome.results.count - outcome.failedCount) of \(outcome.results.count) sent")
                .bFont(.title).foregroundStyle(BColor.textPrimary)
            ForEach(outcome.results) { result in
                HStack {
                    Text(verbatim: result.share.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Spacer()
                    StatusPill(status: result.status)
                }
                .cardStyle().accessibilityElement(children: .combine)
            }
            if outcome.failedCount > 0 {
                Text("\(outcome.refunded.formatted(in: locale)) was returned to your balance for the share that didn't go through. The rest is on its way.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            PrimaryButton("Done") { dismiss() }
        }
    }

    private var failed: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Nothing was sent").bFont(.title).foregroundStyle(BColor.textPrimary)
            Text("Something went wrong before any money left. Your balance is unchanged.").bFont(.body).foregroundStyle(BColor.textSecondary)
            PrimaryButton("Back", action: model.back)
        }
    }
}
