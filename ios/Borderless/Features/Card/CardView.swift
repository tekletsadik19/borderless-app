import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The Borderless Card (#42): spends straight from a wallet balance at the
/// mid-market rate, the retention mechanic Wise and Revolut both anchor on.
/// Phase 3 per the briefing — behind its own feature flag, built against
/// the simulator until a card-issuing partner is signed.
struct CardView: View {
    let model: CardViewModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    if let card = model.card {
                        cardArt(card)
                        controls(card)
                        transactionsSection
                    } else {
                        emptyState
                    }
                }
                .padding(.horizontal, BSpacing.lg)
                .padding(.vertical, BSpacing.lg)
            }
            .background(BColor.background)
            .navigationTitle(Text("Card"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
        .task { await model.load() }
    }

    private var emptyState: some View {
        VStack(spacing: BSpacing.md) {
            Ph(.creditCard, .fill, size: 48).foregroundStyle(BColor.accent)
            VStack(spacing: BSpacing.xs) {
                Text("Get your Borderless Card").bFont(.title).foregroundStyle(BColor.textPrimary)
                Text("Spend straight from your wallet balance, at the same rate you send at.")
                    .bFont(.body).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
            }
            PrimaryButton("Get the card", isLoading: model.isLoading) { Task { await model.issue() } }
        }
        .frame(maxWidth: .infinity)
        .padding(.top, BSpacing.xl)
    }

    private func cardArt(_ card: BorderlessCard) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            HStack {
                Text("Borderless").bFont(.headline).foregroundStyle(BColor.onAccent)
                Spacer()
                Ph(.creditCard, .fill, size: 22).foregroundStyle(BColor.onAccent)
            }
            Spacer(minLength: BSpacing.lg)
            Text(verbatim: "•••• •••• •••• \(card.last4)").bFont(.title).monospacedDigit().foregroundStyle(BColor.onAccent)
            HStack {
                Text(verbatim: String(format: "%02d/%02d", card.expiryMonth, card.expiryYear % 100))
                    .bFont(.callout).monospacedDigit().foregroundStyle(BColor.onAccent.opacity(0.85))
                Spacer()
                Text(verbatim: card.currency.code).bFont(.callout, weight: .semibold).foregroundStyle(BColor.onAccent)
            }
        }
        .padding(BSpacing.lg)
        .frame(height: 200)
        .background(card.isFrozen ? AnyShapeStyle(BColor.textSecondary) : AnyShapeStyle(BGradient.hero), in: RoundedRectangle(cornerRadius: BRadius.lg))
        .opacity(card.isFrozen ? 0.7 : 1)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("Borderless Card ending \(card.last4), \(card.isFrozen ? "frozen" : "active")"))
    }

    private func controls(_ card: BorderlessCard) -> some View {
        VStack(spacing: BSpacing.xs) {
            PrimaryButton(card.isFrozen ? "Unfreeze card" : "Freeze card", style: .secondary) {
                Task { await model.setFrozen(!card.isFrozen) }
            }
            PrimaryButton("Make a test purchase", style: .secondary, isLoading: model.isLoading) {
                Task { await model.simulatePurchase() }
            }
            .disabled(card.isFrozen)
        }
    }

    @ViewBuilder private var transactionsSection: some View {
        if !model.transactions.isEmpty {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("Card activity").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                VStack(spacing: 0) {
                    ForEach(model.transactions) { transaction in
                        CardTransactionRow(transaction: transaction, locale: locale)
                        if transaction.id != model.transactions.last?.id { Divider().overlay(BColor.separator) }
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
            Circle().fill(BColor.surface).frame(width: 40, height: 40)
                .overlay(Ph(.creditCard, .regular, size: 18).foregroundStyle(BColor.ink))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(transaction.merchant).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(transaction.date, style: .date).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer()
            Text(verbatim: "-\(transaction.money.formatted(in: locale))").bFont(.headline).monospacedDigit().foregroundStyle(BColor.textPrimary)
        }
        .frame(minHeight: BSize.row)
        .accessibilityElement(children: .combine)
    }
}
