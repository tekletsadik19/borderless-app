import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Family pot (#28): one shared balance for a parent, with every
/// contribution and payout visible to every member.
struct FamilyPotView: View {
    @State var model: FamilyPotViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var amountPage: AmountKind?
    @State private var inviting = false
    @State private var name = ""
    @State private var beneficiary = ""

    enum AmountKind: String, Identifiable { case contribute, payOut; var id: String { rawValue } }

    var body: some View {
        Group {
            if let pot = model.pot {
                content(pot)
            } else if model.isLoading {
                ServicePage(title: "Family pot", onBack: { dismiss() }) {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 200)
                }
            } else {
                create
            }
        }
        .task { await model.load() }
        .fullScreenCover(item: $amountPage) { kind in
            PotAmountPage(
                title: kind == .contribute ? "Add to the pot" : "Send to \(model.pot?.beneficiaryName ?? "")",
                subtitle: kind == .contribute ? "Everyone in the pot will see it." : "Paid out from the pot's balance.",
                cta: kind == .contribute ? "Add" : "Send"
            ) { euros in
                kind == .contribute ? await model.contribute(euros: euros) : await model.payOut(euros: euros)
            }
        }
        .fullScreenCover(isPresented: $inviting) {
            PotInvitePage(link: model.pot?.inviteLink ?? "") { name, role in await model.invite(name: name, role: role) }
        }
    }

    // MARK: Create

    private var create: some View {
        ServicePage(title: "Family pot", subtitle: "Chip in together for someone you support. Everyone sees what goes in and what is sent.", onBack: { dismiss() }) {
            ServiceEmpty(icon: .users, title: "One shared balance", message: "Held on its own, separate from anyone's money.")
            ServiceField(title: "Pot name", prompt: "Mom's care", text: $name)
            ServiceField(title: "Who it is for", prompt: "Mom", text: $beneficiary)
        } footer: {
            PrimaryButton("Create pot") { Task { await model.create(name: name, beneficiary: beneficiary) } }
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || beneficiary.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    // MARK: The pot

    private func content(_ pot: FamilyPot) -> some View {
        ServicePage(title: LocalizedStringKey(pot.name), subtitle: "For \(pot.beneficiaryName)", onBack: { dismiss() }) {
            balanceCard(pot)
            if let message = model.message { Text(verbatim: message).bFont(.callout).foregroundStyle(BColor.danger) }
            if !model.canWithdraw {
                Label { Text("You can add money. Only members with permission can send from the pot.") } icon: { Ph(.lock, .fill, size: 14) }
                    .bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            members(pot)
            activity(pot)
        } footer: {
            HStack(spacing: BSpacing.xs) {
                PrimaryButton("Add money", icon: .plus) { amountPage = .contribute }
                if model.canWithdraw {
                    PrimaryButton("Send to \(pot.beneficiaryName)", style: .outline, icon: .paperPlaneTilt) { amountPage = .payOut }
                }
            }
        }
    }

    private func balanceCard(_ pot: FamilyPot) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("In the pot").bFont(.callout, weight: .semibold).foregroundStyle(BColor.onHeroMuted)
            Text(verbatim: pot.balance.formatted(in: locale)).bFont(.display).monospacedDigit().foregroundStyle(BColor.onHero)
                .minimumScaleFactor(0.6).lineLimit(1)
            Text("Held on its own, separate from anyone's balance.").bFont(.caption).foregroundStyle(BColor.onHeroMuted)
        }
        .padding(BSpacing.lg)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BGradient.hero, in: RoundedRectangle(cornerRadius: BRadius.lg))
        .accessibilityElement(children: .combine)
    }

    private func members(_ pot: FamilyPot) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack {
                Text("Members").bFont(.headline).foregroundStyle(BColor.textPrimary)
                Spacer()
                if model.isOwner {
                    Button { inviting = true } label: {
                        Label { Text("Invite") } icon: { Ph(.plus, .bold, size: 12) }
                            .bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent).frame(minHeight: 44)
                    }
                    .buttonStyle(.plain)
                }
            }
            ServiceGroup {
                ForEach(pot.members) { member in
                    HStack(spacing: BSpacing.sm) {
                        ServiceTile(text: ActivityFormat.initials(member.name))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: member.name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                            roleLabel(member.role)
                        }
                        Spacer(minLength: BSpacing.xs)
                        if model.isOwner && member.role != .owner {
                            Menu {
                                Button("Can send") { Task { await model.setRole(member, .withdrawer) } }
                                Button("Can only add money") { Task { await model.setRole(member, .contributor) } }
                            } label: {
                                Ph(.dotsThree, .bold, size: 18).foregroundStyle(BColor.textSecondary)
                                    .frame(width: 44, height: 44).contentShape(Rectangle())
                            }
                            .accessibilityLabel(Text("Change what they can do"))
                        }
                    }
                    .padding(.horizontal, BSpacing.sm).frame(minHeight: 68)
                    .accessibilityElement(children: .combine)
                    if member.id != pot.members.last?.id { ServiceDivider() }
                }
            }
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
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Activity").bFont(.headline).foregroundStyle(BColor.textPrimary)
            if pot.entries.isEmpty {
                ServiceEmpty(icon: .clock, title: "Nothing yet", message: "The first contribution shows up here for everyone.")
            } else {
                ServiceGroup {
                    ForEach(pot.entries) { entry in
                        let isIn = entry.kind == .contribution
                        HStack(spacing: BSpacing.sm) {
                            Ph(isIn ? .plus : .paperPlaneTilt, .bold, size: 16)
                                .foregroundStyle(isIn ? BColor.success : BColor.accent)
                                .frame(width: 40, height: 40)
                                .background((isIn ? BColor.success : BColor.accent).opacity(0.12), in: Circle())
                                .accessibilityHidden(true)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(isIn ? "\(entry.memberName) added" : "\(entry.memberName) sent to \(pot.beneficiaryName)")
                                    .bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary).lineLimit(2)
                                Text(ActivityFormat.day(entry.date, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                            }
                            Spacer(minLength: BSpacing.xs)
                            Text(verbatim: (isIn ? "+" : "−") + entry.money.formatted(in: locale)).bFont(.callout, weight: .semibold).monospacedDigit()
                                .foregroundStyle(isIn ? BColor.success : BColor.textPrimary)
                        }
                        .padding(.horizontal, BSpacing.sm).frame(minHeight: 64)
                        .accessibilityElement(children: .combine)
                        if entry.id != pot.entries.last?.id { ServiceDivider(inset: 64) }
                    }
                }
            }
        }
    }
}

/// How much to add or send: the figure first, one button.
struct PotAmountPage: View {
    let title: LocalizedStringKey
    let subtitle: LocalizedStringKey
    let cta: LocalizedStringKey
    let onSubmit: (Int64) async -> Bool
    @State private var text = ""
    @State private var busy = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ServicePage(title: title, subtitle: subtitle, backIcon: .x, onBack: { dismiss() }) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                ServiceAmountField(prefix: "€", prompt: "0", text: $text)
                Text("Amount in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            HStack(spacing: BSpacing.xs) {
                ForEach(Currency.eur.presets, id: \.self) { preset in
                    Button { text = String(preset) } label: {
                        Text(verbatim: preset.formatted()).bFont(.callout, weight: .semibold).monospacedDigit()
                            .foregroundStyle(text == String(preset) ? BColor.onInk : BColor.textPrimary)
                            .frame(maxWidth: .infinity, minHeight: 40)
                            .background(text == String(preset) ? BColor.ink : BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        } footer: {
            PrimaryButton(cta, isLoading: busy) {
                guard let euros = Int64(text), euros > 0 else { return }
                busy = true
                Task { let ok = await onSubmit(euros); busy = false; if ok { dismiss() } }
            }
            .disabled((Int64(text) ?? 0) <= 0 || busy)
        }
    }
}

struct PotInvitePage: View {
    let link: String
    let onInvite: (String, PotRole) async -> Void
    @State private var name = ""
    @State private var canSend = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ServicePage(title: "Invite family", subtitle: "They'll see everything that goes in and out.", onBack: { dismiss() }) {
            ShareLink(item: link) {
                HStack(spacing: BSpacing.sm) {
                    Ph(.navigationArrow, .regular, size: 18).foregroundStyle(BColor.accent)
                        .frame(width: 40, height: 40).background(BColor.accent.opacity(0.12), in: Circle())
                    Text("Share invite link").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Spacer(minLength: 0)
                    Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
                }
                .padding(.horizontal, BSpacing.sm).frame(minHeight: 64)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            .buttonStyle(.plain)
            ServiceField(title: "Or add them by name", prompt: "Their name", text: $name)
            Toggle(isOn: $canSend) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("They can send from the pot").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Otherwise they can only add money.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
            }
            .tint(BColor.accent)
            .padding(BSpacing.md).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        } footer: {
            PrimaryButton("Add member") { Task { await onInvite(name, canSend ? .withdrawer : .contributor); dismiss() } }
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }
}
