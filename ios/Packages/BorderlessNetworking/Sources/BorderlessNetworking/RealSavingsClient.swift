import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `savings.v1.SavingsService`.
///
/// Every call carries the signed-in user's bearer token; the service checks
/// it with identity-auth and takes the user from it, so the app never names
/// a user itself. `token` is typically `RealIdentityClient.validAccessToken`.
/// If it throws (the session is gone) the call fails as `.network`.
public actor RealSavingsClient: SavingsClient {
    private nonisolated let client: any Borderless_Savings_V1_SavingsServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Savings_V1_SavingsServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Savings_V1_SavingsServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw SavingsError.network }
    }

    public func overview() async throws -> SavingsOverview {
        var request = Borderless_Savings_V1_GetSavingsRequest()
        request.currencyCode = "EUR"
        let response = try unwrap(await client.getSavings(request: request, headers: try await headers()))
        return Self.overview(from: response)
    }

    public func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult {
        var request = Borderless_Savings_V1_MoveToSavingsRequest()
        request.idempotencyKey = key
        request.amount = Self.proto(money)
        let response = try unwrap(await client.moveToSavings(request: request, headers: try await headers()))
        return Self.result(status: response.status, balance: response.savingsBalance, reason: response.failureReason)
    }

    public func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult {
        var request = Borderless_Savings_V1_WithdrawFromSavingsRequest()
        request.idempotencyKey = key
        request.amount = Self.proto(money)
        let response = try unwrap(await client.withdrawFromSavings(request: request, headers: try await headers()))
        return Self.result(status: response.status, balance: response.savingsBalance, reason: response.failureReason)
    }

    // MARK: Mapping

    static func overview(from response: Borderless_Savings_V1_GetSavingsResponse) -> SavingsOverview {
        SavingsOverview(
            balance: money(response.balance),
            annualBasisPoints: Int(response.annualBasisPoints),
            // A zero timestamp means the partner's rate could not be fetched.
            rateAsOf: response.rateAsOfUnix > 0 ? Date(timeIntervalSince1970: TimeInterval(response.rateAsOfUnix)) : nil,
            earnedThisMonth: money(response.earnedThisMonth),
            recentCredits: response.recentCredits.map { YieldCredit(day: $0.date, amount: money($0.amount)) },
            yieldEnabled: response.yieldEnabled
        )
    }

    static func result(status: Borderless_Savings_V1_MoveStatus, balance: Borderless_Common_V1_Money, reason: String) -> SavingsMoveResult {
        SavingsMoveResult(balance: money(balance), failure: status == .settled ? nil : failure(reason))
    }

    static func failure(_ reason: String) -> SavingsFailure {
        switch reason {
        case "INSUFFICIENT_FUNDS": .insufficientFunds
        case "PARTNER_UNREACHABLE": .partnerUnavailable
        case "DECLINED": .declined
        case "ACCOUNT_FROZEN": .frozen
        default: .other
        }
    }

    static func money(_ value: Borderless_Common_V1_Money) -> Money {
        Money(minorUnits: value.minorUnits, currency: value.currencyCode.isEmpty ? "EUR" : value.currencyCode)
    }

    static func proto(_ money: Money) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = money.currency
        value.minorUnits = money.minorUnits
        return value
    }

    private func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        if let error = response.error, error.code == .invalidArgument { throw SavingsError.invalidAmount }
        guard let message = response.message else { throw SavingsError.network }
        return message
    }
}
