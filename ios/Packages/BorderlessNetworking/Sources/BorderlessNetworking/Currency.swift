import Foundation

/// A currency a sender can hold and send from. The receiving side is always
/// ETB; these are the sources. Mirrors the wallet accounts the ledger keeps
/// per (owner, currency).
public enum Currency: String, CaseIterable, Sendable, Identifiable, Hashable {
    case eur = "EUR", usd = "USD", gbp = "GBP", sek = "SEK", nok = "NOK"

    public var id: String { rawValue }
    public var code: String { rawValue }

    /// Country whose flag stands for the currency.
    public var regionCode: String {
        switch self {
        case .eur: "EU"
        case .usd: "US"
        case .gbp: "GB"
        case .sek: "SE"
        case .nok: "NO"
        }
    }

    /// Stand-in mid-market rate to birr. The real number comes from `quotes-fx`.
    public var etbRate: Double {
        switch self {
        case .eur: 165
        case .usd: 142
        case .gbp: 192
        case .sek: 14.9
        case .nok: 14.2
        }
    }

    /// About EUR 5 in this currency, in minor units.
    public var minimumSendMinorUnits: Int64 {
        switch self {
        case .eur, .usd, .gbp: 500
        case .sek, .nok: 5_000
        }
    }

    /// Whole-unit amounts offered as one-tap presets.
    public var presets: [Int] {
        switch self {
        case .eur, .usd, .gbp: [50, 100, 200, 500]
        case .sek, .nok: [500, 1_000, 2_000, 5_000]
        }
    }

    public var defaultPreset: Int { presets[1] }

    public func money(_ minorUnits: Int64) -> Money { Money(minorUnits: minorUnits, currency: rawValue) }

    public init?(money: Money) { self.init(rawValue: money.currency) }
}

public extension Money {
    var asCurrency: Currency? { Currency(rawValue: currency) }

    /// The same value in euro minor units, at the stand-in mid-market rates.
    /// For thresholds and totals only, never for settlement.
    func euroMinorUnits() -> Int64 {
        guard let source = asCurrency else { return minorUnits }
        return Int64((Double(minorUnits) * source.etbRate / Currency.eur.etbRate).rounded())
    }
}

/// What the sender holds in one currency.
public struct Balance: Equatable, Identifiable, Sendable {
    public let currency: Currency
    public let minorUnits: Int64
    public var id: Currency { currency }
    public var money: Money { currency.money(minorUnits) }

    public init(currency: Currency, minorUnits: Int64) {
        self.currency = currency
        self.minorUnits = minorUnits
    }
}

public extension Array where Element == Balance {
    /// Everything held, expressed in euro (the base currency).
    var totalInEuro: Money { .eur(reduce(0) { $0 + $1.money.euroMinorUnits() }) }

    func balance(in currency: Currency) -> Int64 { first { $0.currency == currency }?.minorUnits ?? 0 }
}

public enum WalletError: Error, Equatable, Sendable {
    case insufficientFunds
    case network
    /// The account is frozen; no money moves until it is unfrozen.
    case accountFrozen
}

/// How money gets into a balance. Bank is free; card carries a visible fee.
public enum TopUpMethod: String, CaseIterable, Sendable, Identifiable {
    case bank, card
    public var id: String { rawValue }

    /// Stand-in card price; the real one is set by the card processor.
    public static let cardFeeRate = 0.01
    public var feeRate: Double { self == .card ? Self.cardFeeRate : 0 }
}

/// What a top-up costs and adds, shown in full before the sender pays.
public struct TopUpQuote: Equatable, Sendable {
    public let pay: Money
    public let fee: Money
    /// What lands in the balance.
    public let credited: Money
    public let method: TopUpMethod
}

public enum TopUp {
    /// About EUR 5 to EUR 5,000 per top-up, in each currency.
    public static func minimum(for currency: Currency) -> Int64 { currency.minimumSendMinorUnits }
    public static func maximum(for currency: Currency) -> Int64 {
        Int64((5_000 * 100 * Currency.eur.etbRate / currency.etbRate).rounded())
    }

    /// Fee comes on top, so the amount typed is what lands in the balance.
    public static func quote(amount: Money, method: TopUpMethod) -> TopUpQuote {
        let fee = Int64((Double(amount.minorUnits) * method.feeRate).rounded())
        return TopUpQuote(pay: Money(minorUnits: amount.minorUnits + fee, currency: amount.currency), fee: Money(minorUnits: fee, currency: amount.currency), credited: amount, method: method)
    }
}

/// An exchange between two of the sender's own balances.
public struct Conversion: Equatable, Sendable {
    public let from: Money
    public let fee: Money
    /// Units of the target currency per unit of the source, at mid-market.
    public let rate: Double
    public let to: Money
}

public enum Exchange {
    /// Taken from the amount being converted, before the rate is applied.
    public static let feeRate = 0.005

    public static func rate(from: Currency, to: Currency) -> Double { from.etbRate / to.etbRate }

    public static func compute(from: Money, to: Currency) -> Conversion {
        let source = from.asCurrency ?? .eur
        let fee = Int64((Double(from.minorUnits) * feeRate).rounded())
        let rate = rate(from: source, to: to)
        let received = Int64((Double(from.minorUnits - fee) * rate).rounded())
        return Conversion(from: from, fee: Money(minorUnits: fee, currency: from.currency), rate: rate, to: to.money(received))
    }
}

/// One line in the wallet's own history: money in, swapped, or handed back.
/// Transfers are not here; they have their own history.
public struct WalletEntry: Equatable, Identifiable, Sendable {
    public enum Kind: Equatable, Sendable {
        case topUp(TopUpMethod)
        /// Swapped into `to`; `money` is what left.
        case conversion(to: Money)
        /// Returned after a transfer was cancelled or refunded.
        case refund
        /// Moved to or from Savings; `money` is the amount that moved.
        case savings(SavingsDirection)
    }

    public let id: String
    public let kind: Kind
    public let money: Money
    public let date: Date

    public init(id: String, kind: Kind, money: Money, date: Date) {
        self.id = id
        self.kind = kind
        self.money = money
        self.date = date
    }
}

public protocol WalletClient: Sendable {
    func balances() async throws -> [Balance]
    /// Top-ups, conversions and refunds, newest first.
    func entries() async throws -> [WalletEntry]
    /// Takes the money for a transfer out of the balance. Idempotent per reference.
    func debit(_ money: Money, reference: String) async throws
    /// Adds money that arrived by `method`. Idempotent per reference.
    func credit(_ money: Money, method: TopUpMethod, reference: String) async throws
    /// Puts back money taken for a transfer that was cancelled or refunded. Idempotent per reference.
    func refund(_ money: Money, reference: String) async throws
    /// Swaps `from` for `to` between two balances. Idempotent per reference.
    func convert(from: Money, to: Money, reference: String) async throws
    /// Takes `money` out of the balance to put into Savings. Throws `insufficientFunds` if the balance can't cover it. Idempotent per reference.
    func moveToSavings(_ money: Money, reference: String) async throws
    /// Puts `money` back into the balance from Savings. Idempotent per reference.
    func returnFromSavings(_ money: Money, reference: String) async throws
}

/// Simulated wallet: a lived-in sender by default, or empty. Never real money.
public actor StubWalletClient: WalletClient {
    private var held: [Currency: Int64]
    private var applied: Set<String> = []
    private var ledger: [WalletEntry] = []
    private let gate: AccountGate

    public init(seed: [Balance] = StubWalletClient.demoBalances, gate: AccountGate = AccountGate()) {
        self.gate = gate
        held = Dictionary(uniqueKeysWithValues: seed.map { ($0.currency, $0.minorUnits) })
    }

    public static let demoBalances = [
        Balance(currency: .eur, minorUnits: 124_050),
        Balance(currency: .usd, minorUnits: 32_000),
        Balance(currency: .sek, minorUnits: 450_000),
    ]

    public func balances() async throws -> [Balance] {
        try await Task.sleep(for: .milliseconds(200))
        return Currency.allCases.compactMap { currency in held[currency].map { Balance(currency: currency, minorUnits: $0) } }
    }

    public func entries() async throws -> [WalletEntry] { ledger }

    public func debit(_ money: Money, reference: String) async throws {
        if await gate.isFrozen { throw WalletError.accountFrozen }
        guard let currency = money.asCurrency, !applied.contains(reference) else { return }
        applied.insert(reference)
        held[currency] = max(0, (held[currency] ?? 0) - money.minorUnits)
    }

    public func credit(_ money: Money, method: TopUpMethod, reference: String) async throws {
        if await gate.isFrozen { throw WalletError.accountFrozen }
        // A bank confirms in a moment; a card authorises a little faster.
        try await Task.sleep(for: method == .bank ? .milliseconds(1600) : .milliseconds(1000))
        guard let currency = money.asCurrency, !applied.contains(reference) else { return }
        applied.insert(reference)
        held[currency, default: 0] += money.minorUnits
        ledger.insert(WalletEntry(id: reference, kind: .topUp(method), money: money, date: .now), at: 0)
    }

    public func refund(_ money: Money, reference: String) async throws {
        guard let currency = money.asCurrency, !applied.contains(reference) else { return }
        applied.insert(reference)
        held[currency, default: 0] += money.minorUnits
        ledger.insert(WalletEntry(id: reference, kind: .refund, money: money, date: .now), at: 0)
    }

    public func moveToSavings(_ money: Money, reference: String) async throws {
        if await gate.isFrozen { throw WalletError.accountFrozen }
        guard let currency = money.asCurrency, !applied.contains(reference) else { return }
        guard (held[currency] ?? 0) >= money.minorUnits else { throw WalletError.insufficientFunds }
        applied.insert(reference)
        held[currency, default: 0] -= money.minorUnits
        ledger.insert(WalletEntry(id: reference, kind: .savings(.deposited), money: money, date: .now), at: 0)
    }

    public func returnFromSavings(_ money: Money, reference: String) async throws {
        guard let currency = money.asCurrency, !applied.contains(reference) else { return }
        applied.insert(reference)
        held[currency, default: 0] += money.minorUnits
        ledger.insert(WalletEntry(id: reference, kind: .savings(.withdrawn), money: money, date: .now), at: 0)
    }

    public func convert(from: Money, to: Money, reference: String) async throws {
        if await gate.isFrozen { throw WalletError.accountFrozen }
        try await Task.sleep(for: .milliseconds(700))
        guard let source = from.asCurrency, let target = to.asCurrency, !applied.contains(reference) else { return }
        guard (held[source] ?? 0) >= from.minorUnits else { throw WalletError.insufficientFunds }
        applied.insert(reference)
        held[source, default: 0] -= from.minorUnits
        held[target, default: 0] += to.minorUnits
        ledger.insert(WalletEntry(id: reference, kind: .conversion(to: to), money: from, date: .now), at: 0)
    }
}
