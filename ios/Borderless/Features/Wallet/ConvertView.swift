import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Convert between your own balances at the mid-market rate. The fee, the
/// rate and the exact amount you get are on screen before you confirm.
struct ConvertView: View {
    let model: ConvertViewModel
    let onClose: () -> Void
    @Environment(\.locale) private var locale

    var body: some View {
        VStack(spacing: 0) {
            WalletTopBar(onClose: onClose)
            switch model.phase {
            case .editing: editing
            case .processing:
                WalletProcessingView(title: "Converting", detail: "Locking in your rate. This takes a moment.")
            case .done(let receipt): done(receipt)
            }
        }
        .background(BColor.background.ignoresSafeArea())
        .animation(.easeInOut(duration: 0.2), value: model.phase)
    }

    // MARK: Editing

    private var editing: some View {
        ScreenScaffold {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    Text("Convert").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    fromCard
                    swapRow
                    toCard
                    details
                    if model.failed {
                        Text("That didn't go through and nothing was converted. Check your connection and try again.")
                            .bFont(.callout).foregroundStyle(BColor.danger).fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .scrollIndicators(.hidden)
        } footer: {
            VStack(spacing: BSpacing.sm) {
                NumberPad(style: .plain, keySize: 42, onDecimal: model.decimal, onDigit: model.digit, onDelete: model.delete)
                PrimaryButton(buttonTitle) { Task { await model.submit() } }
                    .disabled(!model.canSubmit)
            }
        }
    }

    private var buttonTitle: LocalizedStringKey {
        guard let conversion = model.conversion, model.canSubmit else { return "Convert" }
        return "Convert to \(conversion.to.formatted(in: locale))"
    }

    private var fromCard: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            HStack {
                Text("You convert").bFont(.callout).foregroundStyle(BColor.textSecondary)
                Spacer()
                Text("Available \(model.from.money(model.held).formatted(in: locale))").bFont(.caption)
                    .foregroundStyle(model.isOverBalance ? BColor.danger : BColor.textSecondary)
            }
            HStack(alignment: .center, spacing: BSpacing.xs) {
                HStack(alignment: .top, spacing: 4) {
                    Text(model.from.symbol(in: locale)).bFont(.title).padding(.top, 6)
                    Text(model.entry.display(locale: locale)).bFont(.display).lineLimit(1).minimumScaleFactor(0.5)
                        .contentTransition(.numericText())
                }
                .foregroundStyle(model.entry.text.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textPrimary)
                Spacer(minLength: BSpacing.xs)
                CurrencyChip(currency: model.from, choices: model.sources, caption: { "\($0.code) · \($0.money(model.balanceOf($0)).formatted(in: locale))" }) { model.select(from: $0) }
            }
            if model.isOverBalance {
                Text("You don't have that much \(model.from.code).").bFont(.caption).foregroundStyle(BColor.danger)
            } else if model.isTooSmall {
                Text("The minimum is \(model.from.money(model.from.minimumSendMinorUnits).formatted(in: locale)).").bFont(.caption).foregroundStyle(BColor.danger)
            }
        }
        .padding(BSpacing.md)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))
    }

    private var swapRow: some View {
        HStack {
            Rectangle().fill(BColor.separator).frame(height: 1)
            Button { withAnimation(.snappy) { model.swap() } } label: {
                Ph(.arrowUUpLeft, .bold, size: 18).foregroundStyle(model.canSwap ? BColor.accent : BColor.textSecondary.opacity(0.4))
                    .frame(width: 44, height: 44)
                    .background(BColor.surface, in: Circle())
                    .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .disabled(!model.canSwap)
            .accessibilityLabel(Text("Swap currencies"))
            Rectangle().fill(BColor.separator).frame(height: 1)
        }
    }

    private var toCard: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("You get").bFont(.callout).foregroundStyle(BColor.textSecondary)
            HStack(alignment: .center, spacing: BSpacing.xs) {
                Text(verbatim: model.conversion.map { $0.to.formatted(in: locale) } ?? model.to.money(0).formatted(in: locale))
                    .bFont(.largeTitle).monospacedDigit().lineLimit(1).minimumScaleFactor(0.5)
                    .foregroundStyle(model.conversion == nil ? BColor.textSecondary.opacity(0.4) : BColor.accent)
                    .contentTransition(.numericText())
                Spacer(minLength: BSpacing.xs)
                CurrencyChip(currency: model.to, choices: model.targets, caption: { "\($0.code) · \($0.money(model.balanceOf($0)).formatted(in: locale))" }) { model.select(to: $0) }
            }
        }
        .padding(BSpacing.md)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))
    }

    private var details: some View {
        VStack(spacing: BSpacing.sm) {
            SummaryLine(title: "Rate", value: "1 \(model.from.code) = \(model.rate.rateText(in: locale)) \(model.to.code)")
            SummaryLine(title: "Fee", value: model.conversion.map { $0.fee.formatted(in: locale) } ?? "0.5%")
            Text("Mid-market rate, no markup. Your rate is locked once you confirm.")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .cardStyle()
    }

    // MARK: Done

    private func done(_ receipt: ConvertViewModel.Receipt) -> some View {
        let conversion = receipt.conversion
        return WalletSuccessView(
            headline: "\(conversion.to.formatted(in: locale)) added",
            detail: "\(conversion.from.formatted(in: locale)) was converted to \(conversion.to.currency).",
            rows: [
                ("Rate", "1 \(conversion.from.currency) = \(conversion.rate.rateText(in: locale)) \(conversion.to.currency)"),
                ("Fee", conversion.fee.formatted(in: locale)),
                ("Reference", String(receipt.reference.prefix(8)).uppercased()),
            ],
            secondaryTitle: "Convert more",
            onSecondary: model.convertMore,
            onDone: onClose
        )
    }
}
