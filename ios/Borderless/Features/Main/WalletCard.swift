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
    /// Opens the list of everything beyond Send, Add and Convert.
    var onMore: (() -> Void)?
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
            }
            .accessibilityElement(children: .combine)

            // Balances as plain tabs, not pills: the chosen one is bold with an underline.
            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.lg) {
                    ForEach(balances) { balance in tab(balance) }
                }
            }
            .scrollIndicators(.hidden)

            // Four equal columns, so the icons line up with the rows below.
            HStack(alignment: .top, spacing: 0) {
                action("Send", .paperPlaneTilt, primary: true) { onAction(.send(nil, from: selected)) }
                action("Add money", .plus) { onAction(.addMoney(selected)) }
                action("Convert", .globe) { onAction(.convert(from: selected)) }
                if let onMore { action("More", .dotsThree, onMore) }
            }
        }
    }

    private var total: String { balances.totalInEuro.compact(in: locale) }

    private func tab(_ balance: Balance) -> some View {
        let isSelected = balance.currency == selected
        return Button { selected = balance.currency } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text(balance.currency.code).bFont(.caption)
                    .foregroundStyle(BColor.textSecondary)
                Text(hidden ? Self.mask : balance.money.formatted(in: locale))
                    .bFont(.callout).fontWeight(isSelected ? .bold : .regular).monospacedDigit()
                    .foregroundStyle(isSelected ? BColor.textPrimary : BColor.textSecondary)
                Capsule().fill(isSelected ? BColor.accent : Color.clear).frame(height: 2)
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .accessibilityHint(Text("Send from this balance"))
    }

    /// A round icon with its label beneath, the way Revolut lays out actions.
    private func action(_ title: LocalizedStringKey, _ icon: PhIcon, primary: Bool = false, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            VStack(spacing: BSpacing.xxs) {
                Ph(icon, .bold, size: 20)
                    .foregroundStyle(primary ? BColor.onAccent : BColor.textPrimary)
                    .frame(width: 52, height: 52)
                    .background {
                        if primary { Circle().fill(BGradient.accent) } else { Circle().fill(BColor.surface) }
                    }
                Text(title).bFont(.caption).foregroundStyle(BColor.textPrimary).lineLimit(1).minimumScaleFactor(0.8)
            }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(title))
    }
}
