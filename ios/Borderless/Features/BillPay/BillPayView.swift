import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Pay a bill (#30): the biller confirms who the account belongs to before
/// any money moves, and the receipt says what was paid and to whom.
///
/// Five short steps, each its own page: pick a biller, enter the number, check
/// the name, say how much, and the receipt. The action is always at the bottom.
struct BillPayView: View {
    @State var model: BillPayViewModel
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            switch model.phase {
            case .directory: directory
            case .reference: reference
            case .amount: amount
            case .paying: paying
            case .receipt(let receipt): receiptView(receipt)
            case .failed: failed
            }
        }
        .animation(.easeInOut(duration: 0.2), value: model.phase)
        .task { await model.load() }
    }

    private var billerTitle: LocalizedStringKey { LocalizedStringKey(model.biller?.name ?? "") }

    // MARK: 1. Biller

    private var directory: some View {
        ServicePage(title: "Pay a bill", subtitle: "Pay it directly, so you know exactly what your money did.", onBack: { dismiss() }) {
            HStack(spacing: BSpacing.xs) {
                Ph(.magnifyingGlass, .regular, size: 16).foregroundStyle(BColor.textSecondary)
                TextField("Search billers", text: $model.search).bFont(.body)
                if !model.search.isEmpty {
                    Button { model.search = "" } label: {
                        Ph(.x, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                            .frame(width: 28, height: 28).background(BColor.background, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Clear search"))
                }
            }
            .padding(.horizontal, BSpacing.sm).frame(minHeight: 44)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))

            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.xs) {
                    ServiceChip(title: "All", selected: model.category == nil) { model.category = nil }
                    ForEach(model.categories) { category in
                        ServiceChip(title: LocalizedStringKey(String(localized: category.title, locale: locale)), selected: model.category == category) { model.category = category }
                    }
                }
            }
            .scrollIndicators(.hidden)

            if model.billers.isEmpty {
                ServiceEmpty(icon: .fileText, title: "No billers yet", message: "No billers are available right now.")
            } else if model.visible.isEmpty {
                ServiceEmpty(icon: .magnifyingGlass, title: "No match", message: "Try another name or category.")
            } else {
                ServiceGroup {
                    ForEach(model.visible) { biller in
                        Button { model.choose(biller) } label: {
                            HStack(spacing: BSpacing.sm) {
                                ServiceTile(text: ActivityFormat.initials(biller.name), round: false)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: biller.name).bFont(.headline).foregroundStyle(BColor.textPrimary).multilineTextAlignment(.leading)
                                    Text(String(localized: biller.category.title, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                                }
                                Spacer(minLength: BSpacing.xs)
                                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
                            }
                            .padding(.horizontal, BSpacing.sm).frame(minHeight: 68).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        if biller.id != model.visible.last?.id { ServiceDivider() }
                    }
                }
            }
        }
    }

    // MARK: 2. Number and name check

    private var reference: some View {
        ServicePage(title: billerTitle, subtitle: "We check the name on the account before you pay.", backIcon: .caretLeft, onBack: model.back) {
            ServiceField(title: LocalizedStringKey(model.biller?.referenceLabel ?? ""), prompt: "Number", text: $model.reference, keyboard: .numberPad, monospaced: true)
            if model.referenceError {
                Label { Text("We couldn't find that number. Check it with the biller and try again.") } icon: { Ph(.warningCircle, .bold, size: 16) }
                    .bFont(.callout).foregroundStyle(BColor.danger)
            }
            if let name = model.confirmedName {
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    HStack(spacing: BSpacing.sm) {
                        Ph(.shieldCheck, .fill, size: 22).foregroundStyle(BColor.success)
                            .frame(width: 44, height: 44).background(BColor.success.opacity(0.12), in: Circle())
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("The account is in the name of").bFont(.caption).foregroundStyle(BColor.textSecondary)
                            Text(verbatim: name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                        }
                        Spacer(minLength: 0)
                    }
                    .accessibilityElement(children: .combine)
                    Text("Only continue if this is who you mean to pay.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                .cardStyle()
            }
        } footer: {
            if model.confirmedName != nil {
                PrimaryButton("Yes, that's right", action: model.continueToAmount)
            } else {
                PrimaryButton("Check name", isLoading: model.checking) { Task { await model.confirmReference() } }
                    .disabled(model.reference.filter(\.isNumber).count < 6 || model.checking)
            }
        }
    }

    // MARK: 3. Amount

    private var amount: some View {
        let quote = model.quote
        return ServicePage(title: "How much?", subtitle: "To \(model.confirmedName ?? "") · \(model.biller?.name ?? "")", backIcon: .caretLeft, onBack: model.back) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                ServiceAmountField(prefix: "ETB", prompt: "0", text: Binding(get: { model.amountText }, set: model.setAmount), maxDigits: 6)
                Text("Amount in birr").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            if model.amount.minorUnits > 0 {
                VStack(spacing: BSpacing.sm) {
                    SummaryLine(title: "Bill amount", value: quote.amount.formatted(in: locale))
                    SummaryLine(title: "Fee", value: quote.fee.formatted(in: locale))
                    Divider().overlay(BColor.separator)
                    SummaryLine(title: "You pay", value: quote.pay.formatted(in: locale), emphasized: true)
                    SummaryLine(title: "Paid from", value: String(localized: "Your euro balance", locale: locale))
                }
                .cardStyle()
                if quote.pay.minorUnits > model.balance {
                    Label { Text("Your euro balance doesn't cover this. Add money first.") } icon: { Ph(.warningCircle, .bold, size: 16) }
                        .bFont(.callout).foregroundStyle(BColor.danger)
                }
            }
        } footer: {
            PrimaryButton(model.isVoucher ? "Buy voucher" : "Pay bill") { Task { await model.pay() } }.disabled(!model.canPay)
        }
    }

    // MARK: Paying

    private var paying: some View {
        VStack(spacing: BSpacing.md) {
            ProgressView().controlSize(.large)
            Text("Paying…").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Please stay on this screen.").bFont(.callout).foregroundStyle(BColor.textSecondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(BColor.background.ignoresSafeArea())
    }

    // MARK: Receipt

    private func receiptView(_ receipt: BillReceipt) -> some View {
        ServicePage(title: receipt.category == .voucher ? "Voucher ready" : "Bill paid", subtitle: "\(receipt.amount.formatted(in: locale)) to \(receipt.billerName)", onBack: { dismiss() }) {
            HStack { Spacer(); SuccessBadge(size: 72); Spacer() }.padding(.vertical, BSpacing.xs)
            VStack(spacing: BSpacing.sm) {
                SummaryLine(title: "Paid to", value: receipt.billerName)
                SummaryLine(title: "Account", value: receipt.confirmedName)
                SummaryLine(title: "Reference", value: receipt.reference)
                SummaryLine(title: "Amount", value: receipt.amount.formatted(in: locale))
                Divider().overlay(BColor.separator)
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
                .frame(maxWidth: .infinity, alignment: .leading)
                .cardStyle()
            }
        } footer: {
            PrimaryButton("Done") { dismiss() }
        }
    }

    // MARK: Failed

    private var failed: some View {
        ServicePage(title: "Nothing was paid", subtitle: LocalizedStringKey(model.message ?? ""), backIcon: .caretLeft, onBack: model.back) {
            ServiceEmpty(icon: .warningCircle, title: "Your money is safe", message: "Nothing left your balance.")
        } footer: {
            PrimaryButton("Back", action: model.back)
        }
    }
}
