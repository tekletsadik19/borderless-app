import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The Borderless Card (#42): spends straight from a wallet balance at the
/// mid-market rate. Behind its own feature flag, built against the simulator
/// until a card-issuing partner is signed.
struct CardView: View {
    let model: CardViewModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    var body: some View {
        ServicePage(
            title: "Card",
            subtitle: model.card == nil ? "Spend straight from your wallet balance, at the same rate you send at." : nil,
            onBack: { dismiss() }
        ) {
            if let card = model.card {
                cardArt(card)
                actions(card)
                activity
            } else if model.isLoading {
                ProgressView().frame(maxWidth: .infinity, minHeight: 200)
            } else {
                ServiceEmpty(icon: .creditCard, title: "Get your Borderless Card", message: "No monthly fee. Pay in shops and online from the money you already hold.")
            }
        } footer: {
            if model.card == nil && !model.isLoading {
                PrimaryButton("Get the card") { Task { await model.issue() } }
            }
        }
        .task { await model.load() }
    }

    // MARK: The card

    /// Deep navy with a single soft highlight. Nothing is drawn that a real
    /// card would not have: the name, the currency, a chip, the last four, the expiry.
    private func cardArt(_ card: BorderlessCard) -> some View {
        let frozen = card.isFrozen
        return VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center) {
                Text("Borderless").bFont(.headline).foregroundStyle(.white)
                Spacer()
                Text(verbatim: card.currency.code).bFont(.caption, weight: .semibold).foregroundStyle(.white.opacity(0.75))
            }
            Spacer(minLength: 0)
            chip
            Spacer(minLength: 0)
            HStack(alignment: .lastTextBaseline, spacing: BSpacing.sm) {
                HStack(spacing: 5) { ForEach(0..<4, id: \.self) { _ in Circle().fill(.white.opacity(0.85)).frame(width: 6, height: 6) } }
                    .padding(.bottom, 5)
                Text(verbatim: card.last4).bFont(.title).monospacedDigit().foregroundStyle(.white)
                Spacer()
                Text(verbatim: String(format: "%02d/%02d", card.expiryMonth, card.expiryYear % 100))
                    .bFont(.callout).monospacedDigit().foregroundStyle(.white.opacity(0.75))
            }
        }
        .padding(BSpacing.lg)
        .frame(maxWidth: .infinity)
        .aspectRatio(1.586, contentMode: .fit)
        .background {
            let colors: [Color] = frozen
                ? [Color(red: 0.42, green: 0.46, blue: 0.53), Color(red: 0.29, green: 0.32, blue: 0.38)]
                : [Color(red: 0.07, green: 0.30, blue: 0.72), Color(red: 0.02, green: 0.13, blue: 0.40)]
            RoundedRectangle(cornerRadius: BRadius.lg, style: .continuous)
                .fill(LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing))
                .overlay(
                    RoundedRectangle(cornerRadius: BRadius.lg, style: .continuous)
                        .fill(LinearGradient(colors: [.white.opacity(0.14), .clear], startPoint: .topLeading, endPoint: .center))
                )
        }
        .overlay(alignment: .center) {
            if frozen {
                Label { Text("Frozen") } icon: { Ph(.lock, .fill, size: 14) }
                    .bFont(.callout, weight: .semibold).foregroundStyle(.white)
                    .padding(.horizontal, BSpacing.md).frame(minHeight: 36)
                    .background(.black.opacity(0.35), in: Capsule())
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Borderless Card ending \(card.last4), \(frozen ? "frozen" : "active")"))
    }

    /// A restrained chip: a rounded plate with the usual contact lines.
    private var chip: some View {
        RoundedRectangle(cornerRadius: 7, style: .continuous)
            .fill(LinearGradient(colors: [Color(red: 0.93, green: 0.80, blue: 0.52), Color(red: 0.78, green: 0.63, blue: 0.33)], startPoint: .topLeading, endPoint: .bottomTrailing))
            .frame(width: 44, height: 33)
            .overlay {
                ZStack {
                    Rectangle().fill(.black.opacity(0.18)).frame(height: 1)
                    Rectangle().fill(.black.opacity(0.18)).frame(width: 1)
                    RoundedRectangle(cornerRadius: 4).strokeBorder(.black.opacity(0.18), lineWidth: 1).frame(width: 20, height: 16)
                }
            }
            .accessibilityHidden(true)
    }

    // MARK: Actions

    private func actions(_ card: BorderlessCard) -> some View {
        ServiceGroup {
            actionRow(
                card.isFrozen ? "Unfreeze card" : "Freeze card",
                detail: card.isFrozen ? "Turn it back on for payments." : "Pause payments instantly.",
                icon: .lock, tint: card.isFrozen ? BColor.accent : BColor.textPrimary
            ) { Task { await model.setFrozen(!card.isFrozen) } }
            ServiceDivider()
            actionRow("Make a test purchase", detail: "See how a payment shows up here.", icon: .creditCard, tint: BColor.accent, disabled: card.isFrozen) {
                Task { await model.simulatePurchase() }
            }
        }
    }

    private func actionRow(_ title: LocalizedStringKey, detail: LocalizedStringKey, icon: PhIcon, tint: Color, disabled: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: BSpacing.sm) {
                Ph(icon, .fill, size: 18).foregroundStyle(tint)
                    .frame(width: 40, height: 40).background(tint.opacity(0.1), in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(detail).bFont(.caption).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.leading)
                }
                Spacer(minLength: BSpacing.xs)
                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
            }
            .padding(.horizontal, BSpacing.sm).frame(minHeight: 68).contentShape(Rectangle())
            .opacity(disabled ? 0.4 : 1)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
    }

    // MARK: Activity

    @ViewBuilder private var activity: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Card activity").bFont(.headline).foregroundStyle(BColor.textPrimary)
            if model.transactions.isEmpty {
                Text("Your purchases show up here the moment they happen.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
            } else {
                ServiceGroup {
                    ForEach(model.transactions) { transaction in
                        CardTransactionRow(transaction: transaction, locale: locale)
                        if transaction.id != model.transactions.last?.id { ServiceDivider(inset: 64) }
                    }
                }
            }
        }
    }
}

private struct CardTransactionRow: View {
    let transaction: CardTransaction
    let locale: Locale

    var body: some View {
        HStack(spacing: BSpacing.sm) {
            ServiceTile(text: ActivityFormat.initials(transaction.merchant), size: 40)
            VStack(alignment: .leading, spacing: 2) {
                Text(transaction.merchant).bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary)
                Text(transaction.date, style: .date).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: BSpacing.xs)
            Text(verbatim: "-\(transaction.money.formatted(in: locale))").bFont(.callout, weight: .semibold).monospacedDigit().foregroundStyle(BColor.textPrimary)
        }
        .padding(.horizontal, BSpacing.sm).frame(minHeight: 64)
        .accessibilityElement(children: .combine)
    }
}
