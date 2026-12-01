import AppIntents
import BorderlessNetworking
import Foundation

/// Reads an amount out of what someone said or typed: "50", "fifty euros",
/// "€75.50", "two hundred pounds". Siri's own number parameter hears "50 dollars"
/// as just 50, so the number and the currency are read together here instead.
/// No currency named means euros, the default sender currency.
enum AmountParser {
    static func parse(_ text: String) -> SiriAmount? {
        let lowered = text.lowercased()
        guard let value = number(in: lowered) else { return nil }
        return SiriAmount(amount: value, currency: currency(in: lowered) ?? .eur)
    }

    // MARK: Currency

    private static let currencyWords: [(Currency, [String])] = [
        (.eur, ["€", "eur", "euro", "euros"]),
        (.usd, ["$", "usd", "dollar", "dollars", "buck", "bucks"]),
        (.gbp, ["£", "gbp", "pound", "pounds", "quid"]),
        (.sek, ["sek", "krona", "kronor", "swedish"]),
        (.nok, ["nok", "krone", "kroner", "norwegian"]),
    ]

    private static func currency(in text: String) -> Currency? {
        let words = Set(text.split { !$0.isLetter }.map(String.init))
        for (currency, names) in currencyWords {
            if names.contains(where: { $0.count == 1 ? text.contains($0) : words.contains($0) }) { return currency }
        }
        return nil
    }

    // MARK: Number

    private static func number(in text: String) -> Double? {
        digits(in: text) ?? spelledOut(text)
    }

    /// "50", "75.50", "1,200", "12,5": the first number written with digits.
    private static func digits(in text: String) -> Double? {
        guard let range = text.range(of: #"\d[\d,]*(?:\.\d+)?"#, options: .regularExpression) ?? text.range(of: #"\d+,\d{1,2}\b"#, options: .regularExpression) else { return nil }
        var token = String(text[range])
        // "12,5" is a decimal comma; "1,200" is a thousands separator.
        if let comma = token.lastIndex(of: ","), token.distance(from: comma, to: token.endIndex) <= 3, !token.contains(".") {
            token = token.distance(from: comma, to: token.endIndex) == 4 ? token.replacingOccurrences(of: ",", with: "") : token.replacingOccurrences(of: ",", with: ".")
        } else {
            token = token.replacingOccurrences(of: ",", with: "")
        }
        return Double(token)
    }

    private static let units: [String: Int] = [
        "zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
        "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16,
        "seventeen": 17, "eighteen": 18, "nineteen": 19,
    ]
    private static let tens: [String: Int] = [
        "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90,
    ]

    /// "one hundred and twenty", "two hundred fifty", "a hundred", "fifty five",
    /// "three thousand". Whole numbers up to the millions.
    private static func spelledOut(_ text: String) -> Double? {
        var total = 0, current = 0, found = false
        for word in text.split(whereSeparator: { !$0.isLetter && $0 != "-" }).map({ $0.replacingOccurrences(of: "-", with: " ") }).flatMap({ $0.split(separator: " ").map(String.init) }) {
            if let n = units[word] { current += n; found = true }
            else if let n = tens[word] { current += n; found = true }
            else if word == "hundred" { current = max(current, 1) * 100; found = true }
            else if word == "thousand" { total += max(current, 1) * 1_000; current = 0; found = true }
            else if word == "million" { total += max(current, 1) * 1_000_000; current = 0; found = true }
            else if word == "a" || word == "an" || word == "and" { continue }
        }
        guard found else { return nil }
        return Double(total + current)
    }
}

/// An amount as Siri and Shortcuts pass it around. Siri hears the answer to
/// "How much?" and `AmountQuery` turns it into one of these.
struct AmountEntity: AppEntity {
    static let typeDisplayRepresentation = TypeDisplayRepresentation(name: "Amount")
    static let defaultQuery = AmountQuery()

    let id: String
    let amount: SiriAmount

    init(_ amount: SiriAmount) {
        self.amount = amount
        id = "\(amount.minorUnits)-\(amount.currency.code)"
    }

    init?(id: String) {
        let parts = id.split(separator: "-").map(String.init)
        guard parts.count == 2, let minor = Int64(parts[0]), let currency = Currency(rawValue: parts[1]),
              let amount = SiriAmount(amount: Double(minor) / 100, currency: currency)
        else { return nil }
        self.init(amount)
    }

    var displayRepresentation: DisplayRepresentation {
        let shown = Decimal(amount.minorUnits) / 100
        return DisplayRepresentation(title: "\(shown.formatted(.currency(code: amount.currency.code)))")
    }
}

struct AmountQuery: EntityStringQuery {
    /// What Shortcuts offers to pick from; any other amount is typed or spoken.
    private static let presets: [SiriAmount] = [20, 50, 100, 200].compactMap { SiriAmount(amount: $0, currency: .eur) }

    func entities(for identifiers: [String]) async throws -> [AmountEntity] {
        identifiers.compactMap(AmountEntity.init(id:))
    }

    func entities(matching string: String) async throws -> [AmountEntity] {
        AmountParser.parse(string).map { [AmountEntity($0)] } ?? []
    }

    func suggestedEntities() async throws -> [AmountEntity] {
        Self.presets.map(AmountEntity.init)
    }
}
