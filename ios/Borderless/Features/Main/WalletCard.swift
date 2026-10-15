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

    /// A hidden amount is four asterisks where the figure would be: the
    /// familiar "kept private" mark, centred (a typed "*" would sit high).
    private func mask(size: CGFloat, color: Color) -> some View {
        HStack(spacing: size * 0.12) {
            ForEach(0..<4, id: \.self) { _ in Ph(.asterisk, .bold, size: size) }
        }
        .foregroundStyle(color)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Hidden"))
    }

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
                // The currency symbol reads lighter and smaller than the figure
                // itself (the Stripe/Mercury convention): the number is the point.
                if hidden {
                    mask(size: 30, color: BColor.textPrimary)
                        .frame(height: 52, alignment: .leading)
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 2) {
                        Text(verbatim: Currency.eur.symbol(in: locale)).bFont(.title, weight: .regular).foregroundStyle(BColor.textSecondary)
                        Text(verbatim: totalDigits).bFont(.display).monospacedDigit().foregroundStyle(BColor.textPrimary)
                            .contentTransition(.numericText())
                    }
                    .minimumScaleFactor(0.6).lineLimit(1)
                }
            }
            .accessibilityElement(children: .combine)

            // Balances as plain tabs, not pills: the chosen one is bold with an underline.
            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.lg) {
                    ForEach(balances) { balance in tab(balance) }
                    addCurrencyTab
                }
            }
            .scrollIndicators(.hidden)

            // One shape language per role, not four identical circles: a wide
            // pill for the one primary action, rounded squares for the rest —
            // avatars are the only circles left on the screen.
            VStack(spacing: BSpacing.xs) {
                Button { onAction(.send(nil, from: selected)) } label: {
                    HStack(spacing: BSpacing.xs) {
                        Ph(.paperPlaneTilt, .fill, size: 20)
                        Text("Send money").bFont(.headline)
                    }
                    .foregroundStyle(BColor.onAccent)
                    .frame(maxWidth: .infinity, minHeight: BSize.button)
                    .background(BGradient.accent, in: Capsule())
                }
                .buttonStyle(.plain)
                HStack(spacing: BSpacing.xs) {
                    tile("Add money", .plus) { onAction(.addMoney(selected)) }
                    tile("Convert", .globe) { onAction(.convert(from: selected)) }
                }
            }
        }
    }

    private func tile(_ title: LocalizedStringKey, _ icon: PhIcon, action run: @escaping () -> Void) -> some View {
        Button(action: run) {
            HStack(spacing: BSpacing.xs) {
                Ph(icon, .bold, size: 18).foregroundStyle(BColor.accent)
                    .frame(width: 32, height: 32).background(BColor.accent.opacity(0.12), in: Circle())
                Text(title).bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary).lineLimit(1).minimumScaleFactor(0.8)
            }
            .frame(maxWidth: .infinity, minHeight: 56)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(title))
    }

    private var total: String { balances.totalInEuro.compact(in: locale) }
    private var totalDigits: String {
        balances.totalInEuro.majorUnits.formatted(.number.locale(locale).grouping(.automatic).precision(.fractionLength(0)))
    }

    private func tab(_ balance: Balance) -> some View {
        let isSelected = balance.currency == selected
        return Button { selected = balance.currency } label: {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    FlagIcon(regionCode: balance.currency.regionCode, size: 16)
                        .opacity(isSelected ? 1 : 0.65)
                    Text(balance.currency.code).bFont(.caption)
                        .foregroundStyle(BColor.textSecondary)
                }
                if hidden {
                    mask(size: 12, color: isSelected ? BColor.textPrimary : BColor.textSecondary).frame(height: 20, alignment: .leading)
                } else {
                    Text(balance.money.formatted(in: locale))
                        .bFont(.callout, weight: isSelected ? .bold : .regular).monospacedDigit()
                        .foregroundStyle(isSelected ? BColor.textPrimary : BColor.textSecondary)
                }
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

    private var addCurrencyTab: some View {
        Button { onAction(.addCurrency) } label: {
            VStack(alignment: .leading, spacing: 2) {
                Ph(.plus, .bold, size: 16).foregroundStyle(BColor.textSecondary)
                Capsule().fill(Color.clear).frame(height: 2)
            }
            // A 44pt target: the glyph alone is 16 wide.
            .frame(minWidth: 44, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text("Add a currency"))
    }
}
