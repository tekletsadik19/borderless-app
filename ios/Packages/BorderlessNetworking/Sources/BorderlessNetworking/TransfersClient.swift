import Foundation

/// Where a transfer is. Mirrors `transfers.v1.Status`; the app turns each
/// case into plain-language, localized text.
public enum TransferStatus: Equatable, Sendable {
    case quoteReserved, complianceReview, payInPending, payInSettled, payoutPending
    case completed, failed, cancelled, refunded

    public var isTerminal: Bool {
        switch self {
        case .completed, .failed, .cancelled, .refunded: true
        default: false
        }
    }
}

public struct Transfer: Equatable, Identifiable, Sendable {
    public let id: String
    public let status: TransferStatus
    public let send: Money
    public let receive: Money
    public let recipientName: String
    public let createdAt: Date

    public init(id: String, status: TransferStatus, send: Money, receive: Money, recipientName: String, createdAt: Date) {
        self.id = id
        self.status = status
        self.send = send
        self.receive = receive
        self.recipientName = recipientName
        self.createdAt = createdAt
    }

    public func with(status: TransferStatus) -> Transfer {
        Transfer(id: id, status: status, send: send, receive: receive, recipientName: recipientName, createdAt: createdAt)
    }
}

public enum TransferError: Error, Equatable, Sendable {
    case quoteExpired
    case network
}

public protocol TransfersClient: Sendable {
    /// Idempotent: the same key always returns the same transfer, so a
    /// retry after a dropped connection can never send money twice.
    func create(idempotencyKey: String, quote: Quote, recipient: Recipient) async throws -> Transfer
    /// Emits the transfer each time its status changes, ending at a terminal status.
    func updates(for transfer: Transfer) -> AsyncStream<Transfer>
}

/// Simulated saga. Timeline: safety check, collect payment, pay out,
/// delivered. Two scenarios mirror the backend simulator: 1,000 EUR or
/// more pauses in compliance review for a while, and a recipient account
/// ending in `999` makes the payout fail so the money is returned.
public actor StubTransfersClient: TransfersClient {
    private let step: Duration
    private let holdDuration: Duration
    private var created: [String: Transfer] = [:]

    public init(step: Duration = .milliseconds(1200), holdDuration: Duration = .seconds(6)) {
        self.step = step
        self.holdDuration = holdDuration
    }

    public func create(idempotencyKey: String, quote: Quote, recipient: Recipient) async throws -> Transfer {
        try await Task.sleep(for: .milliseconds(300))
        if let existing = created[idempotencyKey] { return existing }
        guard quote.isLocked else { throw TransferError.quoteExpired }
        let transfer = Transfer(
            id: UUID().uuidString, status: .quoteReserved, send: quote.send, receive: quote.receive,
            recipientName: recipient.displayName, createdAt: Date()
        )
        created[idempotencyKey] = transfer
        failingAccounts[transfer.id] = recipient.accountReference.hasSuffix("999")
        return transfer
    }

    private var failingAccounts: [String: Bool] = [:]

    public nonisolated func updates(for transfer: Transfer) -> AsyncStream<Transfer> {
        let step = step, hold = holdDuration
        return AsyncStream { continuation in
            let task = Task {
                let fails = await self.willFail(transfer.id)
                var plan: [(TransferStatus, Duration)] = [(.complianceReview, step)]
                if transfer.send.minorUnits >= 100_000 { plan[0].1 = hold }
                plan += [(.payInPending, step), (.payInSettled, step), (.payoutPending, step)]
                plan.append(fails ? (.refunded, step) : (.completed, step))
                for (status, duration) in plan {
                    try? await Task.sleep(for: duration)
                    if Task.isCancelled { break }
                    continuation.yield(transfer.with(status: status))
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    private func willFail(_ id: String) -> Bool { failingAccounts[id] ?? false }
}
