import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Close button row shared by the wallet flows, drawn like the Send flow's.
struct WalletTopBar: View {
    let onClose: () -> Void

    var body: some View {
        HStack {
            Button(action: onClose) {
                Ph(.x, .bold, size: 20)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel(Text("Close"))
            .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
            Spacer()
        }
        .frame(height: BSize.topBar)
    }
}

/// A currency shown as flag and code, optionally a menu to pick another.
struct CurrencyChip: View {
    let currency: Currency
    var choices: [Currency] = []
    var caption: ((Currency) -> String)?
    var onPick: (Currency) -> Void = { _ in }

    var body: some View {
        if choices.count > 1 {
            Menu {
                ForEach(choices) { choice in
                    Button { onPick(choice) } label: { Text(caption?(choice) ?? choice.code) }
                }
            } label: { chip(caret: true) }
            .accessibilityLabel(Text("Currency"))
        } else {
            chip(caret: false)
        }
    }

    private func chip(caret: Bool) -> some View {
        HStack(spacing: BSpacing.xxs) {
            FlagIcon(regionCode: currency.regionCode, size: 24)
            Text(currency.code).bFont(.headline).foregroundStyle(BColor.textPrimary)
            if caret { Ph(.caretDown, .bold, size: 12).foregroundStyle(BColor.textSecondary) }
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: 40)
        .background(BColor.surface, in: Capsule())
    }
}

/// One label and value line inside a summary card.
struct SummaryLine: View {
    let title: LocalizedStringKey
    let value: String
    var emphasized = false
    var tint: Color?

    var body: some View {
        HStack {
            Text(title).bFont(emphasized ? .headline : .callout)
                .foregroundStyle(emphasized ? BColor.textPrimary : BColor.textSecondary)
            Spacer(minLength: BSpacing.sm)
            Text(value).bFont(emphasized ? .headline : .callout).monospacedDigit()
                .foregroundStyle(tint ?? BColor.textPrimary)
                .multilineTextAlignment(.trailing)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The last screen of a wallet flow: what changed, and a reference to keep.
struct WalletSuccessView: View {
    let headline: String
    let detail: String
    let rows: [(title: LocalizedStringKey, value: String)]
    let secondaryTitle: LocalizedStringKey
    let onSecondary: () -> Void
    let onDone: () -> Void

    var body: some View {
        ScreenScaffold {
            VStack(spacing: BSpacing.lg) {
                Spacer(minLength: 0)
                Ph(.check, .bold, size: 36)
                    .foregroundStyle(BColor.onAccent)
                    .frame(width: 88, height: 88)
                    .background(BGradient.accent, in: Circle())
                    .accessibilityHidden(true)
                VStack(spacing: BSpacing.xs) {
                    Text(verbatim: headline).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                        .multilineTextAlignment(.center).minimumScaleFactor(0.6)
                    Text(verbatim: detail).bFont(.body).foregroundStyle(BColor.textSecondary)
                        .multilineTextAlignment(.center)
                }
                VStack(spacing: BSpacing.sm) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in SummaryLine(title: row.title, value: row.value) }
                }
                .cardStyle()
                Spacer(minLength: 0)
            }
        } footer: {
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Done", action: onDone)
                PrimaryButton(secondaryTitle, style: .outline, action: onSecondary)
            }
        }
        .sensoryFeedback(.success, trigger: headline)
    }
}

/// Shown while the bank or card confirms. Says exactly what it is waiting for.
struct WalletProcessingView: View {
    let title: LocalizedStringKey
    let detail: LocalizedStringKey

    var body: some View {
        VStack(spacing: BSpacing.md) {
            Spacer()
            ProgressView().controlSize(.large).tint(BColor.accent)
            Text(title).bFont(.title).foregroundStyle(BColor.textPrimary)
            Text(detail).bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
            Spacer()
        }
        .padding(.horizontal, BSpacing.lg)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
    }
}

extension Double {
    /// "1.16" for a rate above one, "0.0862" below it, so small rates keep their meaning.
    func rateText(in locale: Locale) -> String {
        formatted(.number.precision(.fractionLength(self < 1 ? 4 : 2)).locale(locale))
    }
}
