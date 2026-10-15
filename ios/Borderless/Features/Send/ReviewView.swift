import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct ReviewView: View {
    let model: SendViewModel
    @Environment(\.locale) private var locale
    @State private var showsTips = false

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Review your transfer") {
            if let quote = state.lockedQuote, let recipient = state.selected {
                ScrollView {
                    VStack(alignment: .leading, spacing: BSpacing.md) {
                        hero(quote, recipient: recipient)
                        // A flagged transfer needs a tick before Send turns on, so the
                        // reason sits where it can be seen, not below the fold.
                        if !state.riskReasons.isEmpty { safety(state, recipient: recipient) }

                        VStack(spacing: BSpacing.sm) {
                            line("You send", quote.send.formatted(in: locale), emphasized: true)
                            line("Fee", quote.fee.formatted(in: locale))
                            line("Amount converted", Money(minorUnits: quote.send.minorUnits - quote.fee.minorUnits, currency: quote.send.currency).formatted(in: locale))
                            line("Exchange rate", "1 \(quote.send.currency) = \(quote.rate.formatted(.number.precision(.fractionLength(2)).locale(locale))) ETB")
                            if let fee = state.payInFee {
                                line("Card fee", fee.formatted(in: locale))
                                Divider().overlay(BColor.separator)
                                line("You pay in total", Money(minorUnits: quote.send.minorUnits + fee.minorUnits, currency: quote.send.currency).formatted(in: locale), emphasized: true)
                            }
                        }
                        .cardStyle()

                        VStack(spacing: BSpacing.sm) {
                            line("To", "\(recipient.resolvedName) · \(recipient.maskedAccount)")
                            purposeRow(state)
                            payRow(state)
                        }
                        .cardStyle()

                        if state.riskReasons.isEmpty { safety(state, recipient: recipient) }
                        lockBanner(state)
                        SendFailureBanner(failure: state.failure)
                    }
                }
                .scrollIndicators(.hidden)
                .sheet(isPresented: $showsTips) { ScamTipsView() }
            }
        } footer: {
            let expired = state.lockRemaining(now: Date()) == .zero
            PrimaryButton(
                "Send \(state.lockedQuote?.send.formatted(in: locale) ?? "")",
                isLoading: state.isBusy
            ) { model.send(.confirmSend) }
                .disabled(expired || !state.canConfirm)
        }
    }

    /// Required by every licensed provider. One tap opens the list; until it is
    /// answered the row asks for it and Send stays off.
    private func purposeRow(_ state: SendState) -> some View {
        Menu {
            Picker("Purpose", selection: Binding(get: { state.purpose }, set: { if let value = $0 { model.send(.purposeSelected(value)) } })) {
                ForEach(TransferPurpose.allCases) { purpose in Text(purpose.title).tag(Optional(purpose)) }
            }
        } label: {
            HStack {
                Text("Why are you sending?").bFont(.callout).foregroundStyle(BColor.textSecondary)
                Spacer(minLength: BSpacing.xs)
                if let purpose = state.purpose {
                    Text(purpose.title).bFont(.callout).foregroundStyle(BColor.textPrimary)
                } else {
                    Text("Choose").bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent)
                }
                Ph(.caretDown, .bold, size: 10).foregroundStyle(state.purpose == nil ? BColor.accent : BColor.textSecondary)
            }
            .frame(minHeight: 32)
            .contentShape(Rectangle())
        }
        .accessibilityLabel(Text("Why are you sending?"))
    }

    /// Defaults to the sensible choice; only a menu when there is a choice to make.
    @ViewBuilder
    private func payRow(_ state: SendState) -> some View {
        if let method = state.effectivePayIn {
            if state.availablePayIns.count > 1 {
                Menu {
                    Picker("Paying with", selection: Binding(get: { method }, set: { model.send(.payInSelected($0)) })) {
                        ForEach(state.availablePayIns) { option in Text(option.title(currency: state.currency)).tag(option) }
                    }
                } label: {
                    HStack {
                        Text("Paying with").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        Spacer(minLength: BSpacing.xs)
                        Text(method.summaryTitle).bFont(.callout).foregroundStyle(BColor.textPrimary)
                        Ph(.caretDown, .bold, size: 10).foregroundStyle(BColor.textSecondary)
                    }
                    .frame(minHeight: 32)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel(Text("Paying with"))
            } else {
                line("Paying with", method.summaryTitle)
            }
        }
    }

    /// The one number that matters most: what lands, and for whom.
    private func hero(_ quote: Quote, recipient: Recipient) -> some View {
        VStack(spacing: BSpacing.xs) {
            RecipientAvatar(recipient: recipient, size: 56)
            Text("\(recipient.displayName) receives").bFont(.callout).foregroundStyle(BColor.textSecondary)
            Text(verbatim: quote.receive.formatted(in: locale))
                .bFont(.display).foregroundStyle(BColor.textPrimary)
                .lineLimit(1).minimumScaleFactor(0.5).monospacedDigit()
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, BSpacing.xs)
        .accessibilityElement(children: .combine)
    }

    /// A specific warning when this transfer looks risky, a quiet reminder when not.
    @ViewBuilder
    private func safety(_ state: SendState, recipient: Recipient) -> some View {
        let reasons = state.riskReasons
        if reasons.isEmpty {
            HStack(alignment: .top, spacing: BSpacing.xs) {
                Ph(.shieldCheck, .fill, size: 16).foregroundStyle(BColor.textSecondary)
                Text("Only send to people you know and trust.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                Button { showsTips = true } label: {
                    Text("Learn more").bFont(.caption, weight: .semibold).foregroundStyle(BColor.accent)
                }
                .buttonStyle(.plain)
            }
        } else {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                HStack(spacing: BSpacing.xs) {
                    Ph(.warningCircle, .fill, size: 20).foregroundStyle(BColor.gold)
                    Text("Take a moment before you send").bFont(.headline).foregroundStyle(BColor.textPrimary)
                }
                ForEach(reasons, id: \.self) { reason in
                    Text(reason.message(name: recipient.displayName)).bFont(.callout).foregroundStyle(BColor.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Button { model.send(.acknowledgeRisk(!state.acknowledgedRisk)) } label: {
                    HStack(alignment: .top, spacing: BSpacing.xs) {
                        SelectionMark(selected: state.acknowledgedRisk, size: 24)
                        Text("I know this person and I've checked the details.").bFont(.callout).foregroundStyle(BColor.textPrimary)
                            .multilineTextAlignment(.leading)
                    }
                    .frame(minHeight: 44, alignment: .leading)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(state.acknowledgedRisk ? .isSelected : [])
                Button { showsTips = true } label: {
                    Text("How to avoid scams").bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent)
                }
                .buttonStyle(.plain)
            }
            .padding(BSpacing.md)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(BColor.gold.opacity(0.16), in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(BColor.gold.opacity(0.6), lineWidth: 1))
        }
    }

    private func line(_ title: LocalizedStringKey, _ value: LocalizedStringKey, emphasized: Bool = false) -> some View {
        HStack {
            Text(title).bFont(emphasized ? .headline : .callout).foregroundStyle(emphasized ? BColor.textPrimary : BColor.textSecondary)
            Spacer()
            Text(value).bFont(emphasized ? .headline : .callout).foregroundStyle(BColor.textPrimary)
        }
    }

    private func line(_ title: LocalizedStringKey, _ value: String, emphasized: Bool = false) -> some View {
        HStack {
            Text(title).bFont(emphasized ? .headline : .callout).foregroundStyle(emphasized ? BColor.textPrimary : BColor.textSecondary)
            Spacer()
            Text(value).bFont(emphasized ? .headline : .callout).foregroundStyle(BColor.textPrimary).monospacedDigit()
        }
    }

    private func lockBanner(_ state: SendState) -> some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let remaining = state.lockRemaining(now: context.date)
            HStack(spacing: BSpacing.xs) {
                Ph(remaining == .zero ? .warning : .lock, .fill, size: 18)
                    .foregroundStyle(remaining == .zero ? BColor.danger : BColor.accent)
                if remaining == .zero {
                    Text("Rate expired").bFont(.callout).foregroundStyle(BColor.danger)
                } else {
                    Text("Rate locked for \(Self.clock(remaining))").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                Spacer()
            }
        }
    }

    static func clock(_ duration: Duration) -> String {
        let seconds = Int(duration.components.seconds.magnitude) + (duration.components.attoseconds > 0 ? 1 : 0)
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}

extension SendState.RiskReason {
    func message(name: String) -> LocalizedStringKey {
        switch self {
        case .firstTime: "This is your first transfer to \(name). Only send to people you know, and check the name matches who you expect."
        case .large: "This is a large transfer. Once it's paid out we can't take it back, so check the amount and who it's for."
        }
    }
}
