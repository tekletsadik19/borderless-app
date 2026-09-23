import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `transfers.v1.TransfersService` (#24): CreateTransfer
/// starts the Temporal saga, StreamTransferStatus backs the live tracker,
/// CancelTransfer/RequestRefund split on whether pay-in has settled yet
/// (the same boundary `TransferStatus.canCancel` already draws).
///
/// Not wired into the app yet: `SendDependencies.stubs()` still defaults to
/// `StubTransfersClient`, the same way #40's realtime-gateway client stays
/// behind the simulator default until its partner is signed. Construct a
/// `Connect.ProtocolClient` pointed at a live gateway and swap the one line
/// in `SendDependencies` to switch over.
///
/// One gap: `respond(to:with:)` has nowhere to go yet.
/// `compliance.v1.ComplianceService.ClearHold` is documented as "operator
/// tooling only — not called by the sender's own client", and there is no
/// other RPC for the sender to submit a held transfer's requested
/// information. That needs a new backend endpoint before this can be real.
public actor RealTransfersClient: TransfersClient {
    private nonisolated let client: any Borderless_Transfers_V1_TransfersServiceClientInterface
    private let recipients: any RecipientsClient
    private var recipientNames: [String: String] = [:]

    public init(client: Connect.ProtocolClientInterface, recipients: any RecipientsClient) {
        self.client = Borderless_Transfers_V1_TransfersServiceClient(client: client)
        self.recipients = recipients
    }

    public func create(idempotencyKey: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod) async throws -> Transfer {
        var request = Borderless_Transfers_V1_CreateTransferRequest()
        request.idempotencyKey = idempotencyKey
        request.quoteID = quote.id
        request.recipientID = recipient.id
        request.purpose = purpose.rawValue
        let response = try unwrap(await client.createTransfer(request: request, headers: [:]))
        recipientNames[recipient.id] = recipient.displayName
        // CreateTransferRequest has no pay-in field: the saga collects funds
        // itself via partneradapters.v1.InitiatePayIn once created. The
        // sender's method choice is kept here only for the receipt UI.
        return domainTransfer(response.transfer, recipientName: recipient.displayName, payIn: payIn)
    }

    public func cancel(_ transfer: Transfer) async throws -> Transfer {
        guard transfer.status.canCancel else { throw TransferError.tooLate }
        if transfer.status == .payInSettled {
            var request = Borderless_Transfers_V1_RequestRefundRequest()
            request.transferID = transfer.id
            request.reason = "sender requested cancellation"
            let response = try unwrap(await client.requestRefund(request: request, headers: [:]))
            return domainTransfer(response.transfer, recipientName: transfer.recipientName, payIn: transfer.payIn)
        }
        var request = Borderless_Transfers_V1_CancelTransferRequest()
        request.transferID = transfer.id
        let response = try unwrap(await client.cancelTransfer(request: request, headers: [:]))
        guard response.cancelled else { throw TransferError.tooLate }
        return transfer.with(status: .cancelled)
    }

    public func respond(to transfer: Transfer, with response: ReviewResponse) async throws -> Transfer {
        throw TransferError.network
    }

    public nonisolated func updates(for transfer: Transfer) -> AsyncStream<Transfer> {
        AsyncStream { continuation in
            let task = Task {
                var request = Borderless_Transfers_V1_StreamTransferStatusRequest()
                request.transferID = transfer.id
                let stream = client.streamTransferStatus(headers: [:])
                do {
                    try stream.send(request)
                } catch {
                    continuation.finish()
                    return
                }
                for await result in stream.results() {
                    switch result {
                    case .message(let message):
                        let name = await self.name(for: message.transfer.recipientID, fallback: transfer.recipientName)
                        continuation.yield(await self.domainTransfer(message.transfer, recipientName: name, payIn: transfer.payIn))
                    case .complete:
                        continuation.finish()
                        return
                    case .headers:
                        continue
                    }
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func history() async throws -> [Transfer] {
        let response = try unwrap(await client.listTransfers(request: Borderless_Transfers_V1_ListTransfersRequest(), headers: [:]))
        var results: [Transfer] = []
        for transfer in response.transfers {
            let name = await name(for: transfer.recipientID, fallback: transfer.recipientID)
            results.append(domainTransfer(transfer, recipientName: name, payIn: nil))
        }
        return results
    }

    // MARK: Mapping

    private func domainTransfer(_ transfer: Borderless_Transfers_V1_Transfer, recipientName: String, payIn: PayInMethod?) -> Transfer {
        Transfer(
            id: transfer.transferID,
            status: Self.domainStatus(transfer.status),
            send: Money(minorUnits: transfer.sendAmount.minorUnits, currency: transfer.sendAmount.currencyCode),
            receive: Money(minorUnits: transfer.receiveAmount.minorUnits, currency: transfer.receiveAmount.currencyCode),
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
        for person in all { recipientNames[person.id] = person.displayName }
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

    private func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        guard let message = response.message else { throw TransferError.network }
        return message
    }
}
