import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Family pot (#28): one shared balance for a parent, with every
/// contribution and payout visible to every member.
struct FamilyPotView: View {
    @State var model: FamilyPotViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var amountSheet: AmountKind?
    @State private var inviting = false
    @State private var name = ""
    @State private var beneficiary = ""

    enum AmountKind: String, Identifiable { case contribute, payOut; var id: String { rawValue } }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                HStack {
                    ScreenHeading("Family pot")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                if let pot = model.pot { content(pot) } else if !model.isLoading { create }
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
        .task { await model.load() }
        .sheet(item: $amountSheet) { kind in
            PotAmountSheet(title: kind == .contribute ? "Add to the pot" : "Send to \(model.pot?.beneficiaryName ?? "")", cta: kind == .contribute ? "Add" : "Send") { euros in
                kind == .contribute ? await model.contribute(euros: euros) : await model.payOut(euros: euros)
            }
            .presentationDetents([.medium])
        }
        .sheet(isPresented: $inviting) { PotInviteSheet(link: model.pot?.inviteLink ?? "") { name, role in await model.invite(name: name, role: role) }.presentationDetents([.medium]) }
    }

    private var create: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Chip in together for someone you support. Everyone sees what goes in and what is sent.").bFont(.body).foregroundStyle(BColor.textSecondary)
            field("Pot name", "Mom's care", $name)
            field("Who it is for", "Mom", $beneficiary)
            PrimaryButton("Create pot") { Task { await model.create(name: name, beneficiary: beneficiary) } }
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || beneficiary.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    private func field(_ title: LocalizedStringKey, _ prompt: String, _ text: Binding<String>) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xxs) {
            Text(title).bFont(.caption).foregroundStyle(BColor.textSecondary)
            TextField(prompt, text: text).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }

    private func content(_ pot: FamilyPot) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: pot.name).bFont(.callout).foregroundStyle(BColor.textSecondary)
                Text(verbatim: pot.balance.formatted(in: locale)).bFont(.display).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    .minimumScaleFactor(0.6).lineLimit(1)
                Text("Held on its own, separate from anyone's balance.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading).cardStyle()
            if let message = model.message { Text(verbatim: message).bFont(.callout).foregroundStyle(BColor.danger) }
            HStack(spacing: BSpacing.xs) {
                PrimaryButton("Add money", icon: .plus) { amountSheet = .contribute }
                if model.canWithdraw { PrimaryButton("Send to \(pot.beneficiaryName)", style: .outline, icon: .paperPlaneTilt) { amountSheet = .payOut } }
            }
            if !model.canWithdraw {
                Text("You can add money. Only members with permission can send from the pot.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            members(pot)
            activity(pot)
        }
    }

    private func members(_ pot: FamilyPot) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            HStack {
                Text("Members").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
                Spacer()
                if model.isOwner { Button { inviting = true } label: { Text("Invite").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.accent).frame(minHeight: 44) } }
            }
            ForEach(pot.members) { member in
                HStack {
                    Text(verbatim: member.name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Spacer()
                    if model.isOwner && member.role != .owner {
                        Menu {
                            Button("Can send") { Task { await model.setRole(member, .withdrawer) } }
                            Button("Can only add money") { Task { await model.setRole(member, .contributor) } }
                        } label: { roleLabel(member.role) }
                    } else { roleLabel(member.role) }
                }
                .frame(minHeight: 44)
            }
            .padding(.horizontal, BSpacing.sm)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }

    private func roleLabel(_ role: PotRole) -> some View {
        let text: LocalizedStringKey = switch role {
        case .owner: "Owner"
        case .withdrawer: "Can send"
        case .contributor: "Can only add money"
        }
        return Text(text).bFont(.caption).foregroundStyle(BColor.textSecondary)
    }

    private func activity(_ pot: FamilyPot) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Activity").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
            if pot.entries.isEmpty {
                Text("Nothing yet. The first contribution shows up here for everyone.").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            ForEach(pot.entries) { entry in
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(entry.kind == .contribution ? "\(entry.memberName) added" : "\(entry.memberName) sent to \(pot.beneficiaryName)")
                            .bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text(ActivityFormat.day(entry.date, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                    }
                    Spacer()
                    Text(verbatim: (entry.kind == .contribution ? "+" : "−") + entry.money.formatted(in: locale)).bFont(.headline).monospacedDigit()
                        .foregroundStyle(entry.kind == .contribution ? BColor.success : BColor.textPrimary)
                }
                .frame(minHeight: 48).accessibilityElement(children: .combine)
            }
        }
    }
}

struct PotAmountSheet: View {
    let title: LocalizedStringKey
    let cta: LocalizedStringKey
    let onSubmit: (Int64) async -> Bool
    @State private var text = ""
    @State private var busy = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text(title).bFont(.title).foregroundStyle(BColor.textPrimary)
            TextField("100", text: $text).keyboardType(.numberPad).bFont(.display).monospacedDigit()
                .onChange(of: text) { _, new in text = String(new.filter(\.isNumber).prefix(5)) }
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Text("Amount in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
            Spacer(minLength: 0)
            PrimaryButton(cta) {
                guard let euros = Int64(text), euros > 0 else { return }
                busy = true
                Task { let ok = await onSubmit(euros); busy = false; if ok { dismiss() } }
            }
            .disabled((Int64(text) ?? 0) <= 0 || busy)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}

struct PotInviteSheet: View {
    let link: String
    let onInvite: (String, PotRole) async -> Void
    @State private var name = ""
    @State private var canSend = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Invite family").bFont(.title).foregroundStyle(BColor.textPrimary)
            ShareLink(item: link) {
                Label { Text("Share invite link") } icon: { Ph(.navigationArrow, .regular, size: 18) }
                    .bFont(.headline).foregroundStyle(BColor.accent).frame(minHeight: 44)
            }
            TextField("Their name", text: $name).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Toggle(isOn: $canSend) { Text("They can send from the pot").bFont(.body) }.tint(BColor.accent)
            Spacer(minLength: 0)
            PrimaryButton("Add member") { Task { await onInvite(name, canSend ? .withdrawer : .contributor); dismiss() } }
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}
