import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The sender's money at a glance: one total in euro, then every balance as
/// a chip. Tapping a chip picks it as the currency to send from, so what you
/// hold and what you send are one gesture apart. Amounts can be hidden.
struct WalletCard: View {
    let balances: [Balance]
    @Binding var selected: Currency
    @Binding var hidden: Bool
    let onAction: (HomeAction) -> Void
    @Environment(\.locale) private var locale

    private static let mask = "••••"

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                HStack(spacing: BSpacing.xs) {
                    Text("Total balance").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    Button { withAnimation(.snappy) { hidden.toggle() } } label: {
                        Ph(.eye, hidden ? .regular : .fill, size: 18).foregroundStyle(BColor.textSecondary)
                            .frame(width: 32, height: 32)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text(hidden ? "Show balances" : "Hide balances"))
                }
                Text(hidden ? Self.mask : total)
                    .bFont(.display).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    .minimumScaleFactor(0.6).lineLimit(1)
                    .contentTransition(.numericText())
                if balances.count > 1 && !hidden {
                    Text("Other currencies converted at the mid-market rate").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
            }
            .accessibilityElement(children: .combine)

            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.xs) {
                    ForEach(balances) { balance in chip(balance) }
                    Button { onAction(.addMoney(Currency.allCases.first { balances.balance(in: $0) == 0 } ?? selected)) } label: {
                        Ph(.plus, .bold, size: 16).foregroundStyle(BColor.accent)
                            .frame(width: 44, height: 44)
                            .overlay(Circle().strokeBorder(BColor.accent, style: StrokeStyle(lineWidth: 1.5, dash: [4, 4])))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Add a currency"))
                }
                .padding(.vertical, 2)
            }
            .scrollIndicators(.hidden)

            HStack(spacing: BSpacing.xs) {
                action("Add money", .plus) { onAction(.addMoney(selected)) }
                action("Convert", .globe) { onAction(.convert(from: selected)) }
            }
        }
    }

    private var total: String { balances.totalInEuro.compact(in: locale) }

    private func chip(_ balance: Balance) -> some View {
        let isSelected = balance.currency == selected
        return Button { selected = balance.currency } label: {
            HStack(spacing: BSpacing.xs) {
                FlagIcon(regionCode: balance.currency.regionCode, size: 22)
                VStack(alignment: .leading, spacing: 0) {
                    Text(balance.currency.code).bFont(.caption)
                        .foregroundStyle(isSelected ? BColor.onInk.opacity(0.7) : BColor.textSecondary)
                    Text(hidden ? Self.mask : balance.money.formatted(in: locale))
                        .bFont(.callout).fontWeight(.semibold).monospacedDigit()
                        .foregroundStyle(isSelected ? BColor.onInk : BColor.textPrimary)
                }
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 48)
            .background(isSelected ? BColor.ink : BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .accessibilityHint(Text("Send from this balance"))
    }

    private func action(_ title: LocalizedStringKey, _ icon: PhIcon, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            HStack(spacing: BSpacing.xs) {
                Ph(icon, .bold, size: 16)
                Text(title).bFont(.callout).fontWeight(.semibold)
            }
            .foregroundStyle(BColor.textPrimary)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
    }
}
