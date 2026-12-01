import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `quotes.v1.QuotesService`: the rate, fee and amount that
/// arrives are computed there, once, and the app only shows them.
///
/// Every call carries the signed-in user's bearer token (see
/// `RealSavingsClient`). `LockRate` returns only the lock time, so the figures
/// of the quote being locked are kept from `GetQuote` and handed back with
/// `isLocked`; a quote this client never issued is expired.
public actor RealQuotesClient: QuotesClient {
    private nonisolated let client: any Borderless_Quotes_V1_QuotesServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?
    private var issued: [String: Quote] = [:]

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Quotes_V1_QuotesServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Quotes_V1_QuotesServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw QuoteError.network }
    }

    public func getQuote(send: Money) async throws -> Quote {
        var request = Borderless_Quotes_V1_GetQuoteRequest()
        request.sendAmount = Self.proto(send)
        let response = try Self.unwrap(await client.getQuote(request: request, headers: try await headers()))
        let quote = Quote(
            id: response.quoteID,
            send: Self.money(response.sendAmount),
            fee: Self.money(response.fee),
            rate: response.exchangeRate,
            receive: Self.money(response.receiveAmount),
            validFor: .seconds(Int(response.validForSeconds))
        )
        issued[quote.id] = quote
        return quote
    }

    public func lockRate(quoteID: String) async throws -> Quote {
        guard let quote = issued[quoteID] else { throw QuoteError.expired }
        var request = Borderless_Quotes_V1_LockRateRequest()
        request.quoteID = quoteID
        let response = try Self.unwrap(await client.lockRate(request: request, headers: try await headers()))
        let locked = Quote(id: quote.id, send: quote.send, fee: quote.fee, rate: quote.rate, receive: quote.receive,
                           validFor: .seconds(Int(response.lockedForSeconds)), isLocked: true)
        issued[quoteID] = locked
        return locked
    }

    // MARK: Mapping

    private static func proto(_ money: Money) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = money.currency
        value.minorUnits = money.minorUnits
        return value
    }

    private static func money(_ value: Borderless_Common_V1_Money) -> Money {
        Money(minorUnits: value.minorUnits, currency: value.currencyCode)
    }

    /// An amount the service refuses is "too small"; a quote that is gone or
    /// past its time is "expired"; anything else is the network.
    private static func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        if let error = response.error {
            switch error.code {
            case .invalidArgument: throw QuoteError.amountTooSmall
            case .notFound, .failedPrecondition: throw QuoteError.expired
            default: throw QuoteError.network
            }
        }
        guard let message = response.message else { throw QuoteError.network }
        return message
    }
}
