import Foundation

/// A virtual Borderless card, spending straight from one wallet balance at
/// the mid-market rate — the retention mechanic Wise and Revolut both
/// anchor on (#42). Phase 3 per the investor briefing: no card-issuing
/// partner is signed, so this stays behind `StubCardClient` the same way
/// #24's real pay-in and #40's realtime gateway do.
public struct BorderlessCard: Identifiable, Equatable, Sendable {
    public let id: String
    public let last4: String
    public let expiryMonth: Int
    public let expiryYear: Int
    /// Which wallet balance this card spends from.
    public let currency: Currency
    public var isFrozen: Bool
    public let issuedAt: Date

    public init(id: String, last4: String, expiryMonth: Int, expiryYear: Int, currency: Currency, isFrozen: Bool, issuedAt: Date) {
        self.id = id
        self.last4 = last4
        self.expiryMonth = expiryMonth
        self.expiryYear = expiryYear
        self.currency = currency
        self.isFrozen = isFrozen
        self.issuedAt = issuedAt
    }
}

/// One card authorization, always a debit against the card's wallet balance.
public struct CardTransaction: Identifiable, Equatable, Sendable {
    public let id: String
    public let merchant: String
    public let money: Money
    public let date: Date

    public init(id: String, merchant: String, money: Money, date: Date) {
        self.id = id
        self.merchant = merchant
        self.money = money
        self.date = date
    }
}

public enum CardError: Error, Equatable, Sendable {
    case network
    /// No card has been issued yet.
    case notIssued
    case insufficientFunds
    /// The card is frozen; new authorizations are declined.
    case frozen
}

public protocol CardClient: Sendable {
    /// The sender's card, or nil if none has been issued yet.
    func card() async throws -> BorderlessCard?
    func issue(currency: Currency) async throws -> BorderlessCard
    func setFrozen(_ frozen: Bool) async throws -> BorderlessCard
    /// Newest first.
    func transactions() async throws -> [CardTransaction]
}

/// Simulated card: issuing generates a believable card number, and a
/// purchase actually debits the wallet balance the card spends from — the
/// simulator-first pattern this whole app uses, so "a card transaction
/// debits the correct balance" is genuinely exercised, not just displayed.
public actor StubCardClient: CardClient {
    private var issued: BorderlessCard?
    private var ledger: [CardTransaction] = []
    private let wallet: any WalletClient
    private let latency: Duration

    public init(wallet: any WalletClient, latency: Duration = .milliseconds(400)) {
        self.wallet = wallet
        self.latency = latency
    }

    public func card() async throws -> BorderlessCard? {
        try await Task.sleep(for: latency)
        return issued
    }

    public func issue(currency: Currency) async throws -> BorderlessCard {
        try await Task.sleep(for: latency)
        if let issued { return issued }
        let card = BorderlessCard(
            id: UUID().uuidString,
            last4: String(format: "%04d", Int.random(in: 0...9999)),
            expiryMonth: Calendar.current.component(.month, from: .now),
            expiryYear: Calendar.current.component(.year, from: .now) + 3,
            currency: currency, isFrozen: false, issuedAt: .now
        )
        issued = card
        return card
    }

    public func setFrozen(_ frozen: Bool) async throws -> BorderlessCard {
        try await Task.sleep(for: latency)
        guard var card = issued else { throw CardError.notIssued }
        card.isFrozen = frozen
        issued = card
        return card
    }

    public func transactions() async throws -> [CardTransaction] {
        try await Task.sleep(for: latency)
        return ledger
    }

    /// The simulator's stand-in for an authorization arriving over the card
    /// network: debits the card's balance and records the transaction, same
    /// as a real issuer's webhook would. Exposed for the demo "Make a test
    /// purchase" affordance; a real integration replaces this whole method
    /// with a webhook handler, not a client call.
    public func simulatePurchase(merchant: String, amount: Money) async throws -> CardTransaction {
        guard let card = issued else { throw CardError.notIssued }
        guard !card.isFrozen else { throw CardError.frozen }
        try await wallet.debit(amount, reference: UUID().uuidString)
        let transaction = CardTransaction(id: UUID().uuidString, merchant: merchant, money: amount, date: .now)
        ledger.insert(transaction, at: 0)
        return transaction
    }
}
