import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Add money to a balance (#13): amount, how to pay, every cost, confirm.
struct AddMoneyView: View {
    let model: AddMoneyViewModel
    let onClose: () -> Void
    @Environment(\.locale) private var locale

    var body: some View {
        VStack(spacing: 0) {
            WalletTopBar(onClose: onClose)
            switch model.phase {
            case .editing: editing
            case .processing:
                WalletProcessingView(
                    title: model.method == .bank ? "Waiting for your bank" : "Authorising your card",
                    detail: "This takes a few seconds. Please stay on this screen."
                )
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
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Text("Add money").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        amountRow
                        limitLine
                    }
                    presetChips
                    methods
                    summary
                    if model.failed {
                        Text("That didn't go through and you haven't been charged. Check your connection and try again.")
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
        guard let quote = model.quote else { return "Add money" }
        return "Add \(quote.credited.formatted(in: locale))"
    }

    private var amountRow: some View {
        HStack(alignment: .center, spacing: BSpacing.xs) {
            HStack(alignment: .top, spacing: 6) {
                Text(model.currency.symbol(in: locale)).bFont(.title, weight: .regular)
                    .foregroundStyle(BColor.textSecondary).padding(.top, 6)
                Text(model.entry.display(locale: locale)).bFont(.display).lineLimit(1).minimumScaleFactor(0.5)
                    .contentTransition(.numericText())
            }
            .foregroundStyle(model.entry.text.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textPrimary)
            Spacer(minLength: BSpacing.xs)
            CurrencyChip(currency: model.currency, choices: Currency.allCases, caption: caption) { model.currency = $0 }
        }
    }

    private func caption(_ currency: Currency) -> String {
        let held = model.balanceOf(currency)
        return held > 0 ? "\(currency.code) · \(currency.money(held).formatted(in: locale))" : currency.code
    }

    @ViewBuilder private var limitLine: some View {
        switch model.limit {
        case .none:
            Text("Add between \(model.currency.money(TopUp.minimum(for: model.currency)).formatted(in: locale)) and \(model.currency.money(TopUp.maximum(for: model.currency)).formatted(in: locale)) at a time.")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
        case .tooSmall(let minimum):
            Text("The minimum is \(minimum.formatted(in: locale)).").bFont(.callout).foregroundStyle(BColor.danger)
        case .tooLarge(let maximum):
            Text("You can add up to \(maximum.formatted(in: locale)) at a time.").bFont(.callout).foregroundStyle(BColor.danger)
        }
    }

    /// Most top-ups are a round number: one tap instead of five.
    private var presetChips: some View {
        HStack(spacing: BSpacing.xs) {
            ForEach(model.currency.presets, id: \.self) { preset in
                let selected = model.entry.text == String(preset)
                Button { model.setAmount(preset) } label: {
                    Text(verbatim: preset.formatted(.number.locale(locale)))
                        .bFont(.callout, weight: .semibold).monospacedDigit()
                        .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                        .lineLimit(1).minimumScaleFactor(0.8)
                        .frame(maxWidth: .infinity, minHeight: 40)
                        .background(selected ? BColor.ink : BColor.surface, in: Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: model.currency.money(Int64(preset) * 100).formatted(in: locale)))
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
        }
    }

    // MARK: Methods

    /// One grouped list, not two tall cards: the choice reads as a choice.
    private var methods: some View {
        VStack(spacing: 0) {
            ForEach(Array(TopUpMethod.allCases.enumerated()), id: \.element.id) { index, method in
                methodRow(method)
                if index < TopUpMethod.allCases.count - 1 {
                    Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 64)
                }
            }
        }
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    private func methodRow(_ method: TopUpMethod) -> some View {
        let selected = model.method == method
        return Button { model.method = method } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(method == .bank ? .shieldCheck : .creditCard, selected ? .fill : .regular, size: 20)
                    .foregroundStyle(selected ? BColor.onAccent : BColor.accent)
                    .frame(width: 40, height: 40)
                    .background(selected ? AnyShapeStyle(BGradient.accent) : AnyShapeStyle(BColor.accent.opacity(0.12)), in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(methodTitle(method)).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(methodDetail(method)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
                SelectionMark(selected: selected)
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(maxWidth: .infinity, minHeight: 64)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func methodTitle(_ method: TopUpMethod) -> LocalizedStringKey {
        switch method {
        case .bank: model.currency == .eur ? "Bank transfer (SEPA Instant)" : "Bank transfer"
        case .card: "Debit or credit card"
        }
    }

    private func methodDetail(_ method: TopUpMethod) -> LocalizedStringKey {
        switch method {
        case .bank: "Free · usually within seconds"
        case .card: "1% fee · instant"
        }
    }

    // MARK: Summary

    @ViewBuilder private var summary: some View {
        if let quote = model.quote, model.limit == .none {
            VStack(spacing: BSpacing.sm) {
                SummaryLine(title: "Fee", value: quote.fee.minorUnits == 0 ? String(localized: "Free", locale: locale) : quote.fee.formatted(in: locale),
                            tint: quote.fee.minorUnits == 0 ? BColor.success : nil)
                Divider().overlay(BColor.separator)
                SummaryLine(title: "You pay", value: quote.pay.formatted(in: locale), emphasized: true)
                SummaryLine(title: "New balance", value: model.currency.money(model.held + quote.credited.minorUnits).formatted(in: locale))
            }
            .cardStyle()
        }
    }

    // MARK: Done

    private func done(_ receipt: AddMoneyViewModel.Receipt) -> some View {
        WalletSuccessView(
            headline: "\(receipt.credited.formatted(in: locale)) added",
            detail: "Your \(receipt.credited.currency) balance is now \(receipt.balance.formatted(in: locale)).",
            rows: [
                ("Paid by", receipt.method == .bank ? String(localized: "Bank transfer", locale: locale) : String(localized: "Card", locale: locale)),
                ("Reference", String(receipt.reference.prefix(8)).uppercased()),
            ],
            secondaryTitle: "Add more",
            onSecondary: model.addMore,
            onDone: onClose
        )
    }
}
