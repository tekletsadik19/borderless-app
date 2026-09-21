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
                        Text("€").bFont(.largeTitle).padding(.top, 10)
                        Text(state.displayAmount(locale: locale))
                            .bFont(.amount)
                            .lineLimit(1)
                            .minimumScaleFactor(0.5)
                            .contentTransition(.numericText())
                    }
                    .foregroundStyle(state.amountText.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textPrimary)
                    Spacer(minLength: BSpacing.xs)
                    currencyChip("EU", "EUR")
                }
                quoteCard(state)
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

    private func currencyChip(_ region: String, _ code: String) -> some View {
        HStack(spacing: BSpacing.xxs) {
            FlagIcon(regionCode: region, size: 24)
            Text(code).bFont(.headline).foregroundStyle(BColor.textPrimary)
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: 40)
        .background(BColor.surface, in: Capsule())
    }

    @ViewBuilder
    private func quoteCard(_ state: SendState) -> some View {
        if let quote = state.quote, state.quote?.send == state.sendAmount {
            VStack(spacing: BSpacing.sm) {
                row("Fee", quote.fee.formatted(in: locale))
                row("Exchange rate", "1 EUR = \(quote.rate.formatted(.number.precision(.fractionLength(2)).locale(locale))) ETB")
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
