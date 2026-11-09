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
/// - The recipient is named to the server as `<rail>:<account reference>`,
///   which the payout step reads, until a recipients service exists.
/// - Gaps: the server cannot yet cancel a transfer or take a held one's
///   answer (both come back as `tooLate` / `network`), and `respond(to:with:)`
///   has no endpoint.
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

    /// How the server names a recipient: the rail, then the account on it.
    static func serverID(_ recipient: Recipient) -> String { "\(recipient.rail.rawValue):\(recipient.accountReference)" }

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

    public func cancel(_ transfer: Transfer) async throws -> Transfer {
        guard transfer.status.canCancel else { throw TransferError.tooLate }
        // The saga has no cancel yet: the server answers "unimplemented", which
        // the app can only present as "can no longer be stopped".
        var request = Borderless_Transfers_V1_CancelTransferRequest()
        request.transferID = transfer.id
        let response = try unwrap(await client.cancelTransfer(request: request, headers: try await headers()))
        guard response.cancelled else { throw TransferError.tooLate }
        return transfer.with(status: .cancelled)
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

    /// `unauthenticated` and `permissionDenied` are a gone session or a frozen
    /// account; `unimplemented` is a move the saga does not offer yet.
    private func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        if let error = response.error {
            switch error.code {
            case .permissionDenied: throw TransferError.accountFrozen
            case .unimplemented: throw TransferError.tooLate
            case .failedPrecondition, .notFound: throw TransferError.quoteExpired
            default: throw TransferError.network
            }
        }
        guard let message = response.message else { throw TransferError.network }
        return message
    }
}
