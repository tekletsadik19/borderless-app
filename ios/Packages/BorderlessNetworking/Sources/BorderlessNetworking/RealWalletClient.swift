import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `wallet.v1.WalletService`: balances and history come
/// from the ledger, and every move is an idempotent posting under the
/// `reference` the caller gives, so a retry after a dropped connection never
/// moves money twice.
///
/// Every call carries the signed-in user's bearer token; the service checks it
/// with identity-auth and takes the user from it. `token` is typically
/// `RealIdentityClient.validAccessToken`. If it throws (the session is gone)
/// the call fails as `.network`.
///
/// Money here comes from simulated partners until a bank or card partner is
/// signed (the responses say so); it is never real money yet.
///
/// `moveToSavings` and `returnFromSavings` do nothing on purpose: the real
/// Savings service posts the wallet leg to the very same ledger account when
/// it moves money, so posting it here too would take the money twice. Use
/// this client together with `RealSavingsClient`, never with the simulator.
public actor RealWalletClient: WalletClient {
    private nonisolated let client: any Borderless_Wallet_V1_WalletServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Wallet_V1_WalletServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Wallet_V1_WalletServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw WalletError.network }
    }

    // MARK: WalletClient

    public func balances() async throws -> [Balance] {
        let response = try Self.unwrap(await client.getBalances(request: Borderless_Wallet_V1_GetBalancesRequest(), headers: try await headers()))
        let held = response.balances.compactMap { value in
            Currency(rawValue: value.currencyCode).map { Balance(currency: $0, minorUnits: value.minorUnits) }
        }
        // The ledger only knows currencies that have moved. Everyone still has euro
        // and dollar accounts, so a new person sees 0 in both, not a missing one.
        let core = [Currency.eur, .usd].map { currency in held.first { $0.currency == currency } ?? Balance(currency: currency, minorUnits: 0) }
        return core + held.filter { $0.currency != .eur && $0.currency != .usd }
    }

    public func entries() async throws -> [WalletEntry] {
        let response = try Self.unwrap(await client.listEntries(request: Borderless_Wallet_V1_ListEntriesRequest(), headers: try await headers()))
        return response.entries.compactMap(Self.entry)
    }

    public func debit(_ money: Money, reference: String) async throws {
        var request = Borderless_Wallet_V1_DebitRequest()
        request.idempotencyKey = reference
        request.amount = Self.proto(money)
        let response = try Self.unwrap(await client.debit(request: request, headers: try await headers()))
        try Self.require(response.status, reason: response.failureReason)
    }

    public func credit(_ money: Money, method: TopUpMethod, reference: String) async throws {
        var request = Borderless_Wallet_V1_TopUpRequest()
        request.idempotencyKey = reference
        request.method = method == .bank ? .bank : .card
        request.amount = Self.proto(money)
        let response = try Self.unwrap(await client.topUp(request: request, headers: try await headers()))
        try Self.require(response.status, reason: response.failureReason)
    }

    public func refund(_ money: Money, reference: String) async throws {
        var request = Borderless_Wallet_V1_RefundRequest()
        request.idempotencyKey = reference
        request.amount = Self.proto(money)
        let response = try Self.unwrap(await client.refund(request: request, headers: try await headers()))
        try Self.require(response.status, reason: response.failureReason)
    }

    public func convert(from: Money, to: Money, reference: String) async throws {
        var request = Borderless_Wallet_V1_ConvertRequest()
        request.idempotencyKey = reference
        request.from = Self.proto(from)
        request.to = Self.proto(to)
        let response = try Self.unwrap(await client.convert(request: request, headers: try await headers()))
        try Self.require(response.status, reason: response.failureReason)
    }

    /// Savings posts this itself; see the type's documentation.
    public func moveToSavings(_ money: Money, reference: String) async throws {}

    /// Savings posts this itself; see the type's documentation.
    public func returnFromSavings(_ money: Money, reference: String) async throws {}

    // MARK: Mapping

    static func entry(from value: Borderless_Wallet_V1_WalletEntry) -> WalletEntry? {
        let money = Money(minorUnits: value.money.minorUnits, currency: value.money.currencyCode)
        let kind: WalletEntry.Kind
        switch value.kind {
        case .topUp: kind = .topUp(value.method == .bank ? .bank : .card)
        case .refund: kind = .refund
        case .conversion: kind = .conversion(to: Money(minorUnits: value.counterMoney.minorUnits, currency: value.counterMoney.currencyCode))
        default: return nil
        }
        return WalletEntry(id: value.id, kind: kind, money: money, date: Date(timeIntervalSince1970: TimeInterval(value.createdAtUnix)))
    }

    /// A move that did not settle becomes the error the app already knows.
    static func require(_ status: Borderless_Wallet_V1_MoveStatus, reason: String) throws {
        guard status == .settled else {
            throw reason == "INSUFFICIENT_FUNDS" ? WalletError.insufficientFunds : WalletError.network
        }
    }

    static func proto(_ money: Money) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = money.currency
        value.minorUnits = money.minorUnits
        return value
    }

    private static func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        guard let message = response.message else { throw WalletError.network }
        return message
    }
}
