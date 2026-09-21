import BorderlessNetworking
import Foundation

/// What the sender has typed on the number pad, with the same rules as the
/// Send screen: up to five whole digits and two decimals.
struct AmountEntry: Equatable {
    static let maxIntegerDigits = 5
    private(set) var text = ""

    mutating func digit(_ digit: Int) {
        guard (0...9).contains(digit) else { return }
        let parts = text.split(separator: ".", omittingEmptySubsequences: false)
        if parts.count == 2 {
            guard parts[1].count < 2 else { return }
            text += String(digit)
        } else if text == "0" {
            text = String(digit)
        } else if text.count < Self.maxIntegerDigits {
            text += String(digit)
        }
    }

    mutating func decimal() {
        guard !text.contains(".") else { return }
        text = text.isEmpty ? "0." : text + "."
    }

    mutating func delete() {
        guard !text.isEmpty else { return }
        text.removeLast()
    }

    mutating func clear() { text = "" }

    func money(in currency: Currency) -> Money? {
        guard !text.isEmpty, let value = Decimal(string: text, locale: Locale(identifier: "en_US_POSIX")) else { return nil }
        let cents = NSDecimalNumber(decimal: value * 100).rounding(accordingToBehavior: nil).int64Value
        return cents > 0 ? currency.money(cents) : nil
    }

    /// The typed digits with thousands separators, never rounding what was typed.
    func display(locale: Locale) -> String {
        guard !text.isEmpty else { return "0" }
        let parts = text.split(separator: ".", omittingEmptySubsequences: false)
        let integer = Int(parts[0]).map { $0.formatted(.number.locale(locale).grouping(.automatic)) } ?? "0"
        guard parts.count == 2 else { return integer }
        return integer + (locale.decimalSeparator ?? ".") + parts[1]
    }
}
