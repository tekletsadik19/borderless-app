import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `transfers.v1.TransfersService`: CreateTransfer starts the
/// Temporal saga, which takes the money from the sender's wallet, pays the
/// recipient and puts the money back if anything fails.
///
/// Every call carries the signed-in user's bearer token (see
/// `RealSavingsClient`); the service takes the sender from it.
///
/// - The wallet is the only way to pay: the server holds the money in the
///   wallet itself, so this client reports `settlesWalletItself` and the app
///   neither debits nor refunds the balance on its own, it only reloads it.
/// - The public front serves unary calls only, so `updates(for:)` polls
///   `GetTransfer` instead of streaming.
/// - The recipient is named to the server by its saved-recipient ID; the
///   server resolves it and pays only accounts this sender saved.
/// - Cancelling works until the payout starts (see `cancel`). Gap: a held
///   transfer's answer has no endpoint, so `respond(to:with:)` cannot be real.
public actor RealTransfersClient: TransfersClient {
    private nonisolated let client: any Borderless_Transfers_V1_TransfersServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?
    private nonisolated let pollInterval: Duration
    private let recipients: any RecipientsClient
    private var recipientNames: [String: String] = [:]

    public init(client: Connect.ProtocolClientInterface, recipients: any RecipientsClient, token: (@Sendable () async throws -> String)? = nil, pollInterval: Duration = .seconds(1)) {
        self.client = Borderless_Transfers_V1_TransfersServiceClient(client: client)
        self.recipients = recipients
        self.token = token
        self.pollInterval = pollInterval
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Transfers_V1_TransfersServiceClientInterface, recipients: any RecipientsClient, token: (@Sendable () async throws -> String)? = nil, pollInterval: Duration = .milliseconds(10)) {
        self.client = interface
        self.recipients = recipients
        self.token = token
        self.pollInterval = pollInterval
    }

    public nonisolated var settlesWalletItself: Bool { true }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw TransferError.network }
    }

    /// How the server names a recipient: the saved recipient's ID. The
    /// server resolves it as the signed-in sender and pays only that
    /// account, so this client must be used with `RealRecipientsClient`.
    static func serverID(_ recipient: Recipient) -> String { recipient.id }

    public func create(idempotencyKey: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod) async throws -> Transfer {
        var request = Borderless_Transfers_V1_CreateTransferRequest()
        request.idempotencyKey = idempotencyKey
        request.quoteID = quote.id
        request.recipientID = Self.serverID(recipient)
        request.purpose = purpose.rawValue
        let response = try unwrap(await client.createTransfer(request: request, headers: try await headers()))
        recipientNames[Self.serverID(recipient)] = recipient.displayName
        return domainTransfer(response.transfer, recipientName: recipient.displayName, payIn: .wallet, fallback: (quote.send, quote.receive))
    }

    /// Stops a transfer that has not started paying the recipient. Before the money
    /// was taken that is a cancel; once it was, a refund request, which returns it
    /// to the balance. The server answers only after the money is back, so the
    /// transfer that returns is already `cancelled` or `refunded`. A transfer past
    /// that point (the payout began, or it already ended) is `tooLate`.
    public func cancel(_ transfer: Transfer) async throws -> Transfer {
        guard transfer.status.canCancel else { throw TransferError.tooLate }
        if transfer.status == .payInSettled {
            var request = Borderless_Transfers_V1_RequestRefundRequest()
            request.transferID = transfer.id
            request.reason = "sender requested cancellation"
            let response = try unwrap(await client.requestRefund(request: request, headers: try await headers()), refused: .tooLate)
            return domainTransfer(response.transfer, recipientName: transfer.recipientName, payIn: transfer.payIn, fallback: (transfer.send, transfer.receive))
        }
        var request = Borderless_Transfers_V1_CancelTransferRequest()
        request.transferID = transfer.id
        let response = try unwrap(await client.cancelTransfer(request: request, headers: try await headers()), refused: .tooLate)
        guard response.cancelled else { throw TransferError.tooLate }
        // Nothing had been taken yet: the server ended it as cancelled, or, if the
        // money had just been taken, as refunded. Ask which, so the screen is right.
        return try await current(transfer) ?? transfer.with(status: .cancelled)
    }

    /// The server's view of a transfer right now.
    private func current(_ transfer: Transfer) async throws -> Transfer? {
        var request = Borderless_Transfers_V1_GetTransferRequest()
        request.transferID = transfer.id
        guard let response = try? unwrap(await client.getTransfer(request: request, headers: try await headers())) else { return nil }
        return domainTransfer(response.transfer, recipientName: transfer.recipientName, payIn: transfer.payIn, fallback: (transfer.send, transfer.receive))
    }

    public func respond(to transfer: Transfer, with response: ReviewResponse) async throws -> Transfer {
        throw TransferError.network
    }

    public nonisolated func updates(for transfer: Transfer) -> AsyncStream<Transfer> {
        AsyncStream { continuation in
            let task = Task {
                var last = transfer.status
                var failures = 0
                while !Task.isCancelled {
                    do {
                        var request = Borderless_Transfers_V1_GetTransferRequest()
                        request.transferID = transfer.id
                        let response = try await self.unwrap(await client.getTransfer(request: request, headers: try await headers()))
                        failures = 0
                        let name = await self.name(for: response.transfer.recipientID, fallback: transfer.recipientName)
                        let next = await self.domainTransfer(response.transfer, recipientName: name, payIn: transfer.payIn, fallback: (transfer.send, transfer.receive))
                        if next.status != last {
                            last = next.status
                            continuation.yield(next)
                        }
                        if next.status.isTerminal { break }
                    } catch {
                        // A dropped connection is retried a few times, then the tracker stops
                        // and the next history load shows where the transfer got to.
                        failures += 1
                        if failures >= 5 { break }
                    }
                    try? await Task.sleep(for: pollInterval)
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func history() async throws -> [Transfer] {
        let response = try unwrap(await client.listTransfers(request: Borderless_Transfers_V1_ListTransfersRequest(), headers: try await headers()))
        var results: [Transfer] = []
        for transfer in response.transfers {
            let name = await name(for: transfer.recipientID, fallback: transfer.recipientID)
            results.append(domainTransfer(transfer, recipientName: name, payIn: .wallet))
        }
        return results
    }

    // MARK: Mapping

    /// The server fills the amounts in once the quote is reserved, which can be
    /// just after the transfer starts; until then `fallback` (what the sender
    /// confirmed) stands in.
    private func domainTransfer(_ transfer: Borderless_Transfers_V1_Transfer, recipientName: String, payIn: PayInMethod?, fallback: (send: Money, receive: Money)? = nil) -> Transfer {
        let send = transfer.sendAmount.currencyCode.isEmpty ? fallback?.send : Money(minorUnits: transfer.sendAmount.minorUnits, currency: transfer.sendAmount.currencyCode)
        let receive = transfer.receiveAmount.currencyCode.isEmpty ? fallback?.receive : Money(minorUnits: transfer.receiveAmount.minorUnits, currency: transfer.receiveAmount.currencyCode)
        return Transfer(
            id: transfer.transferID,
            status: Self.domainStatus(transfer.status),
            send: send ?? Money(minorUnits: 0, currency: "EUR"),
            receive: receive ?? Money(minorUnits: 0, currency: "ETB"),
            recipientName: recipientName,
            createdAt: Self.date(from: transfer.createdAt) ?? Date(),
            payIn: payIn
        )
    }

    private static func domainStatus(_ status: Borderless_Transfers_V1_Status) -> TransferStatus {
        switch status {
        case .quoteReserved: .quoteReserved
        case .complianceReview: .complianceReview
        case .payInPending: .payInPending
        case .payInSettled: .payInSettled
        case .payoutPending: .payoutPending
        case .completed: .completed
        case .failed: .failed
        case .cancelled: .cancelled
        case .refunded: .refunded
        case .unspecified, .UNRECOGNIZED: .quoteReserved
        }
    }

    private func name(for recipientID: String, fallback: String) async -> String {
        if let cached = recipientNames[recipientID] { return cached }
        guard let all = try? await recipients.list() else { return fallback }
        for person in all { recipientNames[Self.serverID(person)] = person.displayName }
        return recipientNames[recipientID] ?? fallback
    }

    private static let dateFormatter: ISO8601DateFormatter = {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter
    }()

    private static func date(from rfc3339: String) -> Date? {
        dateFormatter.date(from: rfc3339) ?? ISO8601DateFormatter().date(from: rfc3339)
    }

    /// `permissionDenied` is a frozen account. `failedPrecondition` and `notFound`
    /// mean the quote is gone when creating, but for a move on an existing transfer
    /// (`refused`) they mean it is too late.
    private func unwrap<T>(_ response: ResponseMessage<T>, refused: TransferError = .quoteExpired) throws -> T {
        if let error = response.error {
            switch error.code {
            case .permissionDenied: throw TransferError.accountFrozen
            case .failedPrecondition, .notFound: throw refused
            default: throw TransferError.network
            }
        }
        guard let message = response.message else { throw TransferError.network }
        return message
    }
}
