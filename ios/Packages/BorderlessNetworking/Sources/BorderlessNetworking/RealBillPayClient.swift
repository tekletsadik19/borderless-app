import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `billpay.v1.BillPayService`: the service quotes the fee, takes the euros from the sender's
/// wallet itself, pays the biller and books the ledger. So this client reports `settlesWalletItself` and the app
/// neither debits nor refunds the balance on its own, it only reloads it.
///
/// Every call carries the signed-in user's bearer token (see `RealSavingsClient`).
public actor RealBillPayClient: BillPayClient {
    private nonisolated let client: any Borderless_Billpay_V1_BillPayServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Billpay_V1_BillPayServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Billpay_V1_BillPayServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    public nonisolated var settlesWalletItself: Bool { true }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw BillPayError.network }
    }

    public func billers() async throws -> [Biller] {
        let response = try Self.unwrap(await client.listBillers(request: Borderless_Billpay_V1_ListBillersRequest(), headers: try await headers()))
        return response.billers.map { Biller(id: $0.billerID, name: $0.name, category: Self.category($0.category), referenceLabel: $0.referenceLabel) }
    }

    public func confirmName(biller: Biller, reference: String) async throws -> String {
        var request = Borderless_Billpay_V1_ConfirmNameRequest()
        request.billerID = biller.id
        request.reference = reference
        return try Self.unwrap(await client.confirmName(request: request, headers: try await headers()), notFound: .referenceNotFound).confirmedName
    }

    public func quote(amount: Money, from currency: Currency) async throws -> BillQuote {
        var request = Borderless_Billpay_V1_QuoteBillRequest()
        request.amount = Self.proto(amount)
        let response = try Self.unwrap(await client.quoteBill(request: request, headers: try await headers()), invalid: .amountTooSmall)
        return BillQuote(amount: Self.money(response.amount), fee: Self.money(response.fee), pay: Self.money(response.pay), rate: response.rate)
    }

    public func pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String) async throws -> BillReceipt {
        var request = Borderless_Billpay_V1_PayBillRequest()
        request.idempotencyKey = key
        request.billerID = biller.id
        request.reference = reference
        request.confirmedName = confirmedName
        request.amount = Self.proto(quote.amount)
        request.maxPay = Self.proto(quote.pay)
        let receipt = try Self.unwrap(await client.payBill(request: request, headers: try await headers()), invalid: .amountTooSmall).receipt
        guard receipt.status == .paid else { throw receipt.failureReason == "AMOUNT_TOO_SMALL" ? BillPayError.amountTooSmall : BillPayError.network }
        return BillReceipt(
            id: receipt.receiptID, billerName: receipt.billerName, category: Self.category(receipt.category), reference: receipt.reference,
            confirmedName: receipt.confirmedName, amount: Self.money(receipt.amount), paid: Self.money(receipt.paid),
            date: Date(timeIntervalSince1970: TimeInterval(receipt.createdAtUnix)), voucherCode: receipt.voucherCode.isEmpty ? nil : receipt.voucherCode)
    }

    // MARK: Mapping

    static func category(_ value: Borderless_Billpay_V1_Category) -> BillCategory {
        switch value {
        case .school: .school
        case .medical: .medical
        case .airtime: .airtime
        case .voucher: .voucher
        default: .utilities
        }
    }

    static func money(_ value: Borderless_Common_V1_Money) -> Money { Money(minorUnits: value.minorUnits, currency: value.currencyCode) }

    static func proto(_ money: Money) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = money.currency
        value.minorUnits = money.minorUnits
        return value
    }

    /// `permissionDenied` is a frozen account; `invalidArgument` is an amount the service refuses (`invalid`);
    /// `notFound` is a reference the biller does not know (`notFound`).
    static func unwrap<T>(_ response: ResponseMessage<T>, notFound: BillPayError = .network, invalid: BillPayError = .network) throws -> T {
        if let error = response.error {
            switch error.code {
            case .permissionDenied: throw BillPayError.accountFrozen
            case .notFound: throw notFound
            case .invalidArgument: throw invalid == .network ? notFound : invalid
            default: throw BillPayError.network
            }
        }
        guard let message = response.message else { throw BillPayError.network }
        return message
    }
}
