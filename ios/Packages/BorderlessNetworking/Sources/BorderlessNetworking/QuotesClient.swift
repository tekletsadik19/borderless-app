import Foundation

/// A price the sender can see in full before paying: fee first, then the
/// rate, then what arrives. Mirrors `quotes.v1`.
public struct Quote: Equatable, Sendable {
    public let id: String
    public let send: Money
    public let fee: Money
    public let rate: Double
    public let receive: Money
    public let validFor: Duration
    public let isLocked: Bool

    public init(id: String, send: Money, fee: Money, rate: Double, receive: Money, validFor: Duration, isLocked: Bool = false) {
        self.id = id
        self.send = send
        self.fee = fee
        self.rate = rate
        self.receive = receive
        self.validFor = validFor
        self.isLocked = isLocked
    }
}

public enum QuoteError: Error, Equatable, Sendable {
    case amountTooSmall
    case expired
    case network
}

public protocol QuotesClient: Sendable {
    /// A fresh, unlocked quote (valid for about a minute).
    func getQuote(send: Money) async throws -> Quote
    /// Freezes the quote's figures for about 15 minutes so they cannot
    /// change while the sender confirms.
    func lockRate(quoteID: String) async throws -> Quote
}

/// In-memory stand-in with the backend's arithmetic (`quotes.Compute`):
/// the fee is taken from the EUR amount first, then the remainder is
/// converted. Like the real service it remembers what it quoted, so a
/// lock returns the original figures and an unknown quote is expired.
public actor StubQuotesClient: QuotesClient {
    public static let feeRate = 0.015
    public static let exchangeRate = 165.0
    public static let minimumSend = Money.eur(500)

    private let latency: Duration
    private var issued: [String: Quote] = [:]
    /// When set and the tier is premium, the fee is waived (#41).
    private let membership: MembershipGate?

    public init(latency: Duration = .milliseconds(250), membership: MembershipGate? = nil) {
        self.latency = latency
        self.membership = membership
    }

    public static func rate(for currency: String) -> Double {
        Currency(rawValue: currency)?.etbRate ?? exchangeRate
    }

    /// The minimum in the sender's currency (about EUR 5).
    public static func minimum(for currency: String) -> Int64 {
        Currency(rawValue: currency)?.minimumSendMinorUnits ?? minimumSend.minorUnits
    }

    public static func compute(send: Money, feeRate: Double = StubQuotesClient.feeRate) -> (fee: Money, receive: Money) {
        let fee = Int64((Double(send.minorUnits) * feeRate).rounded())
        let net = send.minorUnits - fee
        return (Money(minorUnits: fee, currency: send.currency), .etb(Int64((Double(net) * rate(for: send.currency)).rounded())))
    }

    public func getQuote(send: Money) async throws -> Quote {
        try await Task.sleep(for: latency)
        guard send.minorUnits >= Self.minimum(for: send.currency) else { throw QuoteError.amountTooSmall }
        let isPremium = await membership?.isPremium ?? false
        let (fee, receive) = Self.compute(send: send, feeRate: isPremium ? 0 : Self.feeRate)
        let quote = Quote(id: UUID().uuidString, send: send, fee: fee, rate: Self.rate(for: send.currency), receive: receive, validFor: .seconds(60))
        issued[quote.id] = quote
        return quote
    }

    public func lockRate(quoteID: String) async throws -> Quote {
        try await Task.sleep(for: latency)
        guard let quote = issued[quoteID] else { throw QuoteError.expired }
        let locked = quote.locked()
        issued[quoteID] = locked
        return locked
    }
}

public extension Quote {
    /// The same figures, marked locked for 15 minutes.
    func locked() -> Quote {
        Quote(id: id, send: send, fee: fee, rate: rate, receive: receive, validFor: .seconds(15 * 60), isLocked: true)
    }
}
