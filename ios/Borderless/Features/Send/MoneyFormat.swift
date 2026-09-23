import BorderlessNetworking
import Foundation

extension Money {
    /// "€200.00" / "ETB 32,505.00" in the given locale. Display only.
    func formatted(in locale: Locale) -> String {
        majorUnits.formatted(.currency(code: currency).locale(locale).precision(.fractionLength(2)))
    }
}

extension SendState {
    /// The typed amount with thousands separators, keeping exactly what was
    /// typed after the decimal point ("1,250." / "0.5"), never rounding it.
    func displayAmount(locale: Locale) -> String {
        guard !amountText.isEmpty else { return "0" }
        let parts = amountText.split(separator: ".", omittingEmptySubsequences: false)
        let integer = Int(parts[0]).map { $0.formatted(.number.locale(locale).grouping(.automatic)) } ?? "0"
        guard parts.count == 2 else { return integer }
        return integer + (locale.decimalSeparator ?? ".") + parts[1]
    }
}

extension Recipient {
    var initials: String {
        displayName.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()
    }

    /// "telebirr •••3344": enough to recognise, not enough to leak. Cash
    /// pickup has no account to mask — the location is the point.
    var maskedAccount: String {
        if rail == .cashPickup, let location = CashPickupLocation(rawValue: accountReference) {
            return "\(rail.displayName) · \(location.displayName)"
        }
        return "\(rail.displayName) •••\(accountReference.suffix(4))"
    }
}

extension Currency {
    /// "€", "$", "£", "kr" for the locale, falling back to the code.
    func symbol(in locale: Locale) -> String {
        let formatter = NumberFormatter()
        formatter.locale = locale
        formatter.numberStyle = .currency
        formatter.currencyCode = code
        return formatter.currencySymbol ?? code
    }
}

extension SendState {
    /// Where the money can come from: EUR by bank, plus any balance held.
    var sourceCurrencies: [Currency] {
        var list: [Currency] = [.eur]
        for balance in balances where balance.minorUnits > 0 && !list.contains(balance.currency) { list.append(balance.currency) }
        return list
    }
}
