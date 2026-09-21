import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct AmountView: View {
    let model: SendViewModel
    @Environment(\.locale) private var locale

    var body: some View {
        let state = model.state
        ScreenScaffold {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                Spacer(minLength: 0)
                Text("You send").bFont(.callout).foregroundStyle(BColor.textSecondary)
                HStack(alignment: .center, spacing: BSpacing.xs) {
                    // The euro sign is smaller and raised so it never collides with the digits.
                    HStack(alignment: .top, spacing: 6) {
                        Text(state.currency.symbol(in: locale)).bFont(.largeTitle).padding(.top, 10)
                        Text(state.displayAmount(locale: locale))
                            .bFont(.amount)
                            .lineLimit(1)
                            .minimumScaleFactor(0.5)
                            .contentTransition(.numericText())
                    }
                    .foregroundStyle(state.amountText.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textPrimary)
                    Spacer(minLength: BSpacing.xs)
                    sourceMenu(state)
                }
                quoteCard(state)
                fundingNote(state)
                SendFailureBanner(failure: state.failure)
                Spacer(minLength: 0)
            }
            .frame(maxHeight: .infinity)
        } footer: {
            VStack(spacing: BSpacing.sm) {
                NumberPad(
                    style: .plain,
                    keySize: 54,
                    onDecimal: { model.send(.amountDecimal) },
                    onDigit: { model.send(.amountDigit($0)) },
                    onDelete: { model.send(.amountDelete) }
                )
                PrimaryButton("Continue") { model.send(.continueFromAmount) }
                    .disabled(!state.canContinueFromAmount)
            }
        }
    }

    /// Pick which balance to send from. With only EUR there is nothing to pick.
    @ViewBuilder
    private func sourceMenu(_ state: SendState) -> some View {
        let chip = HStack(spacing: BSpacing.xxs) {
            FlagIcon(regionCode: state.currency.regionCode, size: 24)
            Text(state.currency.code).bFont(.headline).foregroundStyle(BColor.textPrimary)
            if state.sourceCurrencies.count > 1 { Ph(.caretDown, .bold, size: 12).foregroundStyle(BColor.textSecondary) }
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: 40)
        .background(BColor.surface, in: Capsule())
        if state.sourceCurrencies.count > 1 {
            Menu {
                ForEach(state.sourceCurrencies) { currency in
                    Button { model.send(.sourceSelected(currency)) } label: {
                        let held = state.balances.balance(in: currency)
                        Text(held > 0 ? "\(currency.code) · \(currency.money(held).formatted(in: locale))" : "\(currency.code) · bank transfer")
                    }
                }
            } label: { chip }
            .accessibilityLabel(Text("Currency to send from"))
        } else {
            chip
        }
    }

    /// Tells the sender how this transfer is paid, or why it can't be yet.
    @ViewBuilder
    private func fundingNote(_ state: SendState) -> some View {
        if state.sendAmount != nil {
            let held = state.balances.balance(in: state.currency)
            if state.paysFromBalance {
                note("Paid from your \(state.currency.code) balance (\(state.currency.money(held).formatted(in: locale)))", icon: .check, danger: false)
            } else if state.currency == .eur {
                note("Paid by bank transfer (SEPA Instant)", icon: .creditCard, danger: false)
            } else {
                note("Not enough \(state.currency.code). You have \(state.currency.money(held).formatted(in: locale)).", icon: .warningCircle, danger: true)
            }
        }
    }

    private func note(_ text: LocalizedStringKey, icon: PhIcon, danger: Bool) -> some View {
        HStack(spacing: BSpacing.xs) {
            Ph(icon, .fill, size: 16)
            Text(text).bFont(.callout).fixedSize(horizontal: false, vertical: true)
        }
        .foregroundStyle(danger ? BColor.danger : BColor.textSecondary)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func quoteCard(_ state: SendState) -> some View {
        if let quote = state.quote, state.quote?.send == state.sendAmount {
            VStack(spacing: BSpacing.sm) {
                row("Fee", quote.fee.formatted(in: locale))
                row("Exchange rate", "1 \(quote.send.currency) = \(quote.rate.formatted(.number.precision(.fractionLength(2)).locale(locale))) ETB")
                Divider().overlay(BColor.separator)
                HStack {
                    Text("They receive").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Spacer()
                    HStack(spacing: BSpacing.xs) {
                        FlagIcon(regionCode: "ET", size: 22)
                        Text(quote.receive.formatted(in: locale)).bFont(.headline).foregroundStyle(BColor.textPrimary).monospacedDigit()
                    }
                }
            }
            .cardStyle()
        } else if state.isQuoting {
            HStack(spacing: BSpacing.xs) {
                ProgressView()
                Text("Updating…").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            .frame(maxWidth: .infinity, minHeight: 96)
            .cardStyle()
        } else if state.failure == nil {
            Text("Enter an amount to see exactly what arrives.")
                .bFont(.callout)
                .foregroundStyle(BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func row(_ title: LocalizedStringKey, _ value: String) -> some View {
        HStack {
            Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
            Spacer()
            Text(value).bFont(.callout).foregroundStyle(BColor.textPrimary).monospacedDigit()
        }
    }
}

extension View {
    /// Soft gray rounded container used for grouped figures.
    func cardStyle() -> some View {
        padding(BSpacing.md)
            .frame(maxWidth: .infinity)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }
}
