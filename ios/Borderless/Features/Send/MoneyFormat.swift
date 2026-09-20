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

    /// "telebirr •••3344": enough to recognise, not enough to leak.
    var maskedAccount: String {
        "\(rail.displayName) •••\(accountReference.suffix(4))"
    }
}
