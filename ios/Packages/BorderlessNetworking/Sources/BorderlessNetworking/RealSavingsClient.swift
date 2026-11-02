import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `savings.v1.SavingsService`.
///
/// Not wired into the app yet: `SendDependencies.stubs()` defaults to
/// `StubSavingsClient`, the same way the transfers and realtime clients stay
/// behind the simulator until their partner is signed. Construct a
/// `Connect.ProtocolClient` pointed at a live gateway (one that forwards the
/// signed-in user as `x-user-id`) and swap the one line in `SendDependencies`.
public actor RealSavingsClient: SavingsClient {
    private nonisolated let client: any Borderless_Savings_V1_SavingsServiceClientInterface

    public init(client: Connect.ProtocolClientInterface) {
        self.client = Borderless_Savings_V1_SavingsServiceClient(client: client)
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Savings_V1_SavingsServiceClientInterface) {
        self.client = interface
    }

    public func overview() async throws -> SavingsOverview {
        var request = Borderless_Savings_V1_GetSavingsRequest()
        request.currencyCode = "EUR"
        let response = try unwrap(await client.getSavings(request: request, headers: [:]))
        return Self.overview(from: response)
    }

    public func moveIn(_ money: Money, key: String) async throws -> SavingsMoveResult {
        var request = Borderless_Savings_V1_MoveToSavingsRequest()
        request.idempotencyKey = key
        request.amount = Self.proto(money)
        let response = try unwrap(await client.moveToSavings(request: request, headers: [:]))
        return Self.result(status: response.status, balance: response.savingsBalance, reason: response.failureReason)
    }

    public func moveOut(_ money: Money, key: String) async throws -> SavingsMoveResult {
        var request = Borderless_Savings_V1_WithdrawFromSavingsRequest()
        request.idempotencyKey = key
        request.amount = Self.proto(money)
        let response = try unwrap(await client.withdrawFromSavings(request: request, headers: [:]))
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
