import Foundation

public enum BillCategory: String, CaseIterable, Identifiable, Sendable {
    case school, medical, utilities, airtime, voucher
    public var id: String { rawValue }
}

/// Something a sender can pay directly. Each is switched on by its own flag.
public struct Biller: Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let category: BillCategory
    /// What the biller calls the number to enter: "Student ID", "Contract number".
    public let referenceLabel: String
    public init(id: String, name: String, category: BillCategory, referenceLabel: String) {
        self.id = id
        self.name = name
        self.category = category
        self.referenceLabel = referenceLabel
    }
}

/// What the sender pays in their own currency for an amount in birr.
public struct BillQuote: Equatable, Sendable {
    public let amount: Money
    public let fee: Money
    /// What leaves the sender's balance.
    public let pay: Money
    public let rate: Double
}

/// The receipt names what was paid and to whom (#30).
public struct BillReceipt: Equatable, Identifiable, Sendable {
    public let id: String
    public let billerName: String
    public let category: BillCategory
    public let reference: String
    public let confirmedName: String
    public let amount: Money
    public let paid: Money
    public let date: Date
    /// Set for gift vouchers: the code the family member redeems in store.
    public let voucherCode: String?
}

public enum BillPayError: Error, Equatable, Sendable { case referenceNotFound, amountTooSmall, accountFrozen, network }

public protocol BillPayClient: Sendable {
    func billers() async throws -> [Biller]
    /// The name the biller has on file for `reference`, shown before anything is paid.
    func confirmName(biller: Biller, reference: String) async throws -> String
    /// What the amount costs in the sender's currency, from the service (the client never computes a fee).
    func quote(amount: Money, from currency: Currency) async throws -> BillQuote
    /// True when the service takes the money from the wallet itself, so the app must not debit or refund it too.
    var settlesWalletItself: Bool { get }
    /// Idempotent per `key`.
    func pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String) async throws -> BillReceipt
}

public extension BillPayClient {
    var settlesWalletItself: Bool { false }
}

public actor StubBillPayClient: BillPayClient {
    public static let feeRate = 0.01
    public static let minimumBirr: Int64 = 50_00
    private var receipts: [String: BillReceipt] = [:]
    private let gate: AccountGate

    public init(gate: AccountGate = AccountGate()) { self.gate = gate }

    public static let directory: [Biller] = [
        Biller(id: "aais", name: "Addis Ababa International School", category: .school, referenceLabel: "Student ID"),
        Biller(id: "bole-academy", name: "Bole Academy", category: .school, referenceLabel: "Student ID"),
        Biller(id: "black-lion", name: "Black Lion Hospital", category: .medical, referenceLabel: "Patient card number"),
        Biller(id: "st-paul", name: "St. Paul's Hospital", category: .medical, referenceLabel: "Patient card number"),
        Biller(id: "eeu", name: "Ethiopian Electric Utility", category: .utilities, referenceLabel: "Contract number"),
        Biller(id: "aawsa", name: "Addis Ababa Water", category: .utilities, referenceLabel: "Customer number"),
        Biller(id: "ethio-telecom", name: "Ethio telecom airtime", category: .airtime, referenceLabel: "Phone number"),
        Biller(id: "shoa-voucher", name: "Shoa Supermarket gift voucher", category: .voucher, referenceLabel: "Their phone number"),
    ]

    public func billers() async throws -> [Biller] { Self.directory }

    private static let names = ["Abebe K.", "Tigist M.", "Yonas B.", "Selamawit G.", "Dawit A.", "Meron T."]

    public func confirmName(biller: Biller, reference: String) async throws -> String {
        try await Task.sleep(for: .milliseconds(400))
        let digits = reference.filter(\.isNumber)
        guard digits.count >= 6 else { throw BillPayError.referenceNotFound }
        let index = digits.compactMap(\.wholeNumberValue).reduce(0, +) % Self.names.count
        return Self.names[index]
    }

    public func quote(amount: Money, from currency: Currency) async throws -> BillQuote {
        let base = Int64((Double(amount.minorUnits) / currency.etbRate).rounded(.up))
        let fee = Int64((Double(base) * Self.feeRate).rounded(.up))
        return BillQuote(amount: amount, fee: currency.money(fee), pay: currency.money(base + fee), rate: currency.etbRate)
    }

    public func pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String) async throws -> BillReceipt {
        if let existing = receipts[key] { return existing }
        if await gate.isFrozen { throw BillPayError.accountFrozen }
        guard quote.amount.minorUnits >= Self.minimumBirr else { throw BillPayError.amountTooSmall }
        try await Task.sleep(for: .milliseconds(800))
        let code = biller.category == .voucher ? Self.code(from: key) : nil
        let receipt = BillReceipt(
            id: "bill-\(key.prefix(8))", billerName: biller.name, category: biller.category, reference: reference,
            confirmedName: confirmedName, amount: quote.amount, paid: quote.pay, date: .now, voucherCode: code)
        receipts[key] = receipt
        return receipt
    }

    static func code(from key: String) -> String {
        var hash: UInt64 = 0xcbf29ce484222325
        for byte in key.utf8 { hash = (hash ^ UInt64(byte)) &* 0x100000001b3 }
        let text = String(hash, radix: 36, uppercase: true).padding(toLength: 8, withPad: "0", startingAt: 0)
        return "BL-\(text.prefix(4))-\(text.dropFirst(4).prefix(4))"
    }
}
