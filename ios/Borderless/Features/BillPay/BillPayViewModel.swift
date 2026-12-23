import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class BillPayViewModel {
    enum Phase: Equatable { case directory, reference, amount, paying, receipt(BillReceipt), failed }

    private(set) var phase: Phase = .directory
    private(set) var billers: [Biller] = []
    private(set) var biller: Biller?
    private(set) var confirmedName: String?
    private(set) var checking = false
    private(set) var referenceError = false
    private(set) var message: String?
    var search = ""
    var category: BillCategory?
    var reference = ""
    var amountText = ""
    let balance: Int64

    private let client: any BillPayClient
    private let wallet: any WalletClient
    private let flags: FeatureFlags
    private let currency: Currency = .eur
    private var key = UUID().uuidString

    init(client: any BillPayClient, wallet: any WalletClient, flags: FeatureFlags, balance: Int64) {
        self.client = client
        self.wallet = wallet
        self.flags = flags
        self.balance = balance
    }

    func load() async { billers = ((try? await client.billers()) ?? []).filter(flags.isOn) }

    /// Categories that still have a live biller; the rest are hidden, not greyed out.
    var categories: [BillCategory] { BillCategory.allCases.filter { c in billers.contains { $0.category == c } } }

    var visible: [Biller] {
        billers.filter { biller in
            (category == nil || biller.category == category)
                && (search.trimmingCharacters(in: .whitespaces).isEmpty || biller.name.localizedCaseInsensitiveContains(search))
        }
    }

    func choose(_ biller: Biller) {
        self.biller = biller
        reference = ""
        confirmedName = nil
        referenceError = false
        phase = .reference
    }

    func back() {
        switch phase {
        case .amount: phase = .reference
        case .reference, .failed: phase = .directory
        default: break
        }
    }

    /// The biller's own name for the account shows before any money moves.
    func confirmReference() async {
        guard let biller else { return }
        checking = true
        referenceError = false
        do {
            confirmedName = try await client.confirmName(biller: biller, reference: reference)
        } catch {
            confirmedName = nil
            referenceError = true
        }
        checking = false
    }

    func continueToAmount() { if confirmedName != nil { phase = .amount } }

    var amount: Money { .etb((Int64(amountText) ?? 0) * 100) }
    /// The service's price for `amount`; nil until it answers, so nothing can be paid on a guess.
    private(set) var quote: BillQuote?
    private var quoteTask: Task<Void, Never>?
    var isVoucher: Bool { biller?.category == .voucher }
    var canPay: Bool { amount.minorUnits >= StubBillPayClient.minimumBirr && quote.map { $0.amount == amount && $0.pay.minorUnits <= balance } == true }

    func setAmount(_ text: String) {
        amountText = String(text.filter(\.isNumber).prefix(6))
        quoteTask?.cancel()
        quote = nil
        let wanted = amount
        guard wanted.minorUnits > 0 else { return }
        quoteTask = Task { [client, currency] in
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled, let fresh = try? await client.quote(amount: wanted, from: currency), !Task.isCancelled else { return }
            quote = fresh
        }
    }

    /// Waits for the price of the amount just typed (tests, and `pay`).
    func settleQuote() async { await quoteTask?.value }

    func pay() async {
        await settleQuote()
        guard let biller, let name = confirmedName, canPay, let quote else { return }
        let serverSettles = client.settlesWalletItself
        phase = .paying
        if !serverSettles {
            do { try await wallet.debit(quote.pay, reference: "bill-\(key)") } catch { message = String(localized: "We couldn't take that from your balance."); phase = .failed; return }
        }
        do {
            let receipt = try await client.pay(biller: biller, reference: reference, confirmedName: name, quote: quote, key: key)
            phase = .receipt(receipt)
        } catch {
            if !serverSettles { try? await wallet.refund(quote.pay, reference: "bill-\(key)-back") }
            message = String(localized: "The payment didn't go through. Your balance is unchanged.")
            key = UUID().uuidString
            phase = .failed
        }
    }
}

extension BillCategory {
    var title: String.LocalizationValue {
        switch self {
        case .school: "School fees"
        case .medical: "Medical"
        case .utilities: "Utilities"
        case .airtime: "Airtime"
        case .voucher: "Gift vouchers"
        }
    }
}
