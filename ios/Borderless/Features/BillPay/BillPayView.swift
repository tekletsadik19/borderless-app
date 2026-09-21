import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Pay a bill (#30): the biller confirms who the account belongs to before
/// any money moves, and the receipt says what was paid and to whom.
struct BillPayView: View {
    @State var model: BillPayViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                HStack {
                    ScreenHeading("Pay a bill")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                switch model.phase {
                case .directory: directory
                case .reference: reference
                case .amount: amount
                case .paying: ProgressView().controlSize(.large).frame(maxWidth: .infinity, minHeight: 240)
                case .receipt(let receipt): receiptView(receipt)
                case .failed: failed
                }
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
        .task { await model.load() }
    }

    // MARK: Directory

    private var directory: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Pay it directly, so you know exactly what your money did.").bFont(.body).foregroundStyle(BColor.textSecondary)
            TextField("Search billers", text: $model.search).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: BSpacing.xs) {
                    chip("All", selected: model.category == nil) { model.category = nil }
                    ForEach(model.categories) { c in
                        chip(LocalizedStringKey(String(localized: c.title, locale: locale)), selected: model.category == c) { model.category = c }
                    }
                }
            }
            if model.billers.isEmpty {
                Text("No billers are available right now.").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            ForEach(model.visible) { biller in
                Button { model.choose(biller) } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: biller.name).bFont(.headline).foregroundStyle(BColor.textPrimary).multilineTextAlignment(.leading)
                            Text(String(localized: biller.category.title, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                        }
                        Spacer(minLength: BSpacing.xs)
                        Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                    }
                    .padding(BSpacing.sm).frame(minHeight: BSize.row)
                    .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                }
                .buttonStyle(.plain)
            }
        }
    }

    private func chip(_ title: LocalizedStringKey, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title).bFont(.callout).fontWeight(.semibold)
                .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                .padding(.horizontal, BSpacing.sm).frame(minHeight: 44)
                .background(selected ? BColor.ink : BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain).accessibilityAddTraits(selected ? .isSelected : [])
    }

    // MARK: Reference

    private var reference: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text(verbatim: model.biller?.name ?? "").bFont(.title).foregroundStyle(BColor.textPrimary)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: model.biller?.referenceLabel ?? "").bFont(.caption).foregroundStyle(BColor.textSecondary)
                TextField("", text: $model.reference).keyboardType(.numberPad).bFont(.title).monospacedDigit()
                    .onChange(of: model.reference) { _, _ in }
                    .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            if model.referenceError {
                Text("We couldn't find that number. Check it with the biller and try again.").bFont(.callout).foregroundStyle(BColor.danger)
            }
            if let name = model.confirmedName {
                HStack(spacing: BSpacing.sm) {
                    Ph(.shieldCheck, .fill, size: 22).foregroundStyle(BColor.success)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("The account is in the name of").bFont(.caption).foregroundStyle(BColor.textSecondary)
                        Text(verbatim: name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    }
                }
                .cardStyle().accessibilityElement(children: .combine)
                Text("Only continue if this is who you mean to pay.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                PrimaryButton("Yes, that's right", action: model.continueToAmount)
            } else {
                PrimaryButton("Check name") { Task { await model.confirmReference() } }
                    .disabled(model.reference.filter(\.isNumber).count < 6 || model.checking)
            }
            PrimaryButton("Back", style: .outline, action: model.back)
        }
    }

    // MARK: Amount

    private var amount: some View {
        let quote = model.quote
        return VStack(alignment: .leading, spacing: BSpacing.md) {
            Text(verbatim: model.biller?.name ?? "").bFont(.title).foregroundStyle(BColor.textPrimary)
            Text("To \(model.confirmedName ?? "")").bFont(.callout).foregroundStyle(BColor.textSecondary)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Amount in birr").bFont(.caption).foregroundStyle(BColor.textSecondary)
                TextField("1000", text: Binding(get: { model.amountText }, set: model.setAmount)).keyboardType(.numberPad)
                    .bFont(.display).monospacedDigit().minimumScaleFactor(0.6)
                    .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            if model.amount.minorUnits > 0 {
                VStack(spacing: BSpacing.sm) {
                    SummaryLine(title: "Bill amount", value: quote.amount.formatted(in: locale))
                    SummaryLine(title: "Fee", value: quote.fee.formatted(in: locale))
                    SummaryLine(title: "You pay", value: quote.pay.formatted(in: locale), emphasized: true)
                    SummaryLine(title: "Paid from", value: String(localized: "Your euro balance", locale: locale))
                }
                .cardStyle()
                if quote.pay.minorUnits > model.balance {
                    Text("Your euro balance doesn't cover this. Add money first.").bFont(.callout).foregroundStyle(BColor.danger)
                }
            }
            PrimaryButton(model.isVoucher ? "Buy voucher" : "Pay bill") { Task { await model.pay() } }.disabled(!model.canPay)
            PrimaryButton("Back", style: .outline, action: model.back)
        }
    }

    // MARK: Receipt

    private func receiptView(_ receipt: BillReceipt) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Ph(.check, .bold, size: 30).foregroundStyle(Color.white).frame(width: 72, height: 72)
                .background(BColor.success, in: Circle()).accessibilityHidden(true)
            Text(receipt.category == .voucher ? "Voucher ready" : "Bill paid").bFont(.title).foregroundStyle(BColor.textPrimary)
            VStack(spacing: BSpacing.sm) {
                SummaryLine(title: "Paid to", value: receipt.billerName)
                SummaryLine(title: "Account", value: receipt.confirmedName)
                SummaryLine(title: "Reference", value: receipt.reference)
                SummaryLine(title: "Amount", value: receipt.amount.formatted(in: locale))
                SummaryLine(title: "You paid", value: receipt.paid.formatted(in: locale), emphasized: true)
                SummaryLine(title: "Date", value: receipt.date.formatted(.dateTime.day().month(.wide).year().hour().minute().locale(locale)))
            }
            .cardStyle()
            if let code = receipt.voucherCode {
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("Redemption code").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    Text(verbatim: code).bFont(.title).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    ShareLink(item: "Your Borderless gift voucher code: \(code)") {
                        Label { Text("Share the code") } icon: { Ph(.navigationArrow, .regular, size: 18) }
                            .bFont(.headline).foregroundStyle(BColor.accent).frame(minHeight: 44)
                    }
                }
                .cardStyle()
            }
            PrimaryButton("Done") { dismiss() }
        }
    }

    private var failed: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Nothing was paid").bFont(.title).foregroundStyle(BColor.textPrimary)
            Text(verbatim: model.message ?? "").bFont(.body).foregroundStyle(BColor.textSecondary)
            PrimaryButton("Back", action: model.back)
        }
    }
}
