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
    public let purpose: TransferPurpose?
    public let payIn: PayInMethod?
    /// Present while the transfer is being checked (status `complianceReview`).
    public let review: TransferReview?
    /// Set only for a cash-pickup recipient (#45): what the recipient shows,
    /// with ID, at the agent location to collect the money.
    public let pickupCode: String?

    public init(id: String, status: TransferStatus, send: Money, receive: Money, recipientName: String, createdAt: Date, purpose: TransferPurpose? = nil, payIn: PayInMethod? = nil, review: TransferReview? = nil, pickupCode: String? = nil) {
        self.id = id
        self.status = status
        self.send = send
        self.receive = receive
        self.recipientName = recipientName
        self.createdAt = createdAt
        self.purpose = purpose
        self.payIn = payIn
        self.review = review
        self.pickupCode = pickupCode
    }

    /// The same transfer in a new status. The review only lives while it is being checked, so it is dropped unless passed.
    public func with(status: TransferStatus, review: TransferReview? = nil) -> Transfer {
        Transfer(id: id, status: status, send: send, receive: receive, recipientName: recipientName, createdAt: createdAt, purpose: purpose, payIn: payIn, review: review, pickupCode: pickupCode)
    }
}

public enum TransferError: Error, Equatable, Sendable {
    case quoteExpired
    case network
    /// The account is frozen; nothing can be sent until it is unfrozen.
    case accountFrozen
    /// Payout has started; the money can no longer be stopped.
    case tooLate
    /// The transfer is not waiting on anything from the sender.
    case notWaiting
}

public protocol TransfersClient: Sendable {
    /// Idempotent: the same key always returns the same transfer, so a
    /// retry after a dropped connection can never send money twice.
    func create(idempotencyKey: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod) async throws -> Transfer
    /// Stops a transfer that has not been paid out and returns the money.
    func cancel(_ transfer: Transfer) async throws -> Transfer
    /// Answers a request for information on a transfer that is being checked.
    func respond(to transfer: Transfer, with response: ReviewResponse) async throws -> Transfer
    /// Emits the transfer each time its status changes, ending at a terminal status.
    func updates(for transfer: Transfer) -> AsyncStream<Transfer>
    /// Past transfers, newest first.
    func history() async throws -> [Transfer]
    /// True when the server takes the money from the wallet and gives it back
    /// itself, so the app must not debit or refund the balance: it only reloads it.
    var settlesWalletItself: Bool { get }
}

public extension TransfersClient {
    func history() async throws -> [Transfer] { [] }
    var settlesWalletItself: Bool { false }
}

/// Simulated saga. Timeline: safety check, collect payment, pay out,
/// delivered. Two scenarios mirror the backend simulator: 1,000 EUR or
/// more pauses in compliance review for a while, and a recipient account
/// ending in `999` makes the payout fail so the money is returned.
public actor StubTransfersClient: TransfersClient {
    private let step: Duration
    private let holdDuration: Duration
    private var created: [String: Transfer] = [:]

    private let seed: [Transfer]
    private let gate: AccountGate

    public init(step: Duration = .milliseconds(1200), holdDuration: Duration = .seconds(6), seed: [Transfer] = [], gate: AccountGate = AccountGate()) {
        self.gate = gate
        self.step = step
        self.holdDuration = holdDuration
        self.seed = seed
    }

    public func history() async throws -> [Transfer] {
        try await Task.sleep(for: .milliseconds(250))
        return (Array(created.values) + seed).sorted { $0.createdAt > $1.createdAt }
    }

    /// A believable few months for the simulator build: a monthly send to
    /// family, a school payment, one refunded payout. Simulated data only.
    public static func demoHistory(recipients: [Recipient], now: Date = Date()) -> [Transfer] {
        guard let first = recipients.first else { return [] }
        let names = recipients.map(\.displayName)
        let plan: [(days: Double, eur: Int64, name: String, status: TransferStatus)] = [
            (1.2, 200, first.displayName, .completed),
            (9, 150, names[min(1, names.count - 1)], .completed),
            (33, 200, first.displayName, .completed),
            (41, 80, names[min(2, names.count - 1)], .refunded),
            (63, 200, first.displayName, .completed),
            (94, 300, names[min(1, names.count - 1)], .completed),
        ]
        return plan.enumerated().map { index, item in
            let quote = StubQuotesClient.compute(send: .eur(item.eur * 100))
            return Transfer(
                id: "demo-\(index)", status: item.status, send: .eur(item.eur * 100), receive: quote.receive,
                recipientName: item.name, createdAt: now.addingTimeInterval(-item.days * 86_400)
            )
        }
    }

    public func create(idempotencyKey: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod) async throws -> Transfer {
        try await Task.sleep(for: .milliseconds(300))
        if await gate.isFrozen { throw TransferError.accountFrozen }
        if let existing = created[idempotencyKey] { return existing }
        guard quote.isLocked else { throw TransferError.quoteExpired }
        let transfer = Transfer(
            id: UUID().uuidString, status: .quoteReserved, send: quote.send, receive: quote.receive,
            recipientName: recipient.displayName, createdAt: Date(), purpose: purpose, payIn: payIn,
            pickupCode: recipient.rail == .cashPickup ? Self.pickupCode() : nil
        )
        created[idempotencyKey] = transfer
        failingAccounts[transfer.id] = recipient.accountReference.hasSuffix("999")
        return transfer
    }

    /// Simulator scenarios by amount: from EUR 1,000 the sender is asked where the money
    /// came from and the transfer waits for the answer; from EUR 3,000 the review ends
    /// with the money returned. Small transfers pass an automatic check.
    public static let reviewThresholdEuro: Int64 = 100_000
    public static let declineThresholdEuro: Int64 = 300_000

    private var failingAccounts: [String: Bool] = [:]
    private var responses: [String: ReviewResponse] = [:]
    private var waiting: Set<String> = []
    private var latest: [String: TransferStatus] = [:]
    private var cancelled: Set<String> = []

    public func cancel(_ transfer: Transfer) async throws -> Transfer {
        try await Task.sleep(for: .milliseconds(300))
        let status = latest[transfer.id] ?? transfer.status
        guard status.canCancel else { throw TransferError.tooLate }
        cancelled.insert(transfer.id)
        return transfer.with(status: .cancelled)
    }

    public func respond(to transfer: Transfer, with response: ReviewResponse) async throws -> Transfer {
        try await Task.sleep(for: .milliseconds(400))
        guard waiting.contains(transfer.id) else { throw TransferError.notWaiting }
        waiting.remove(transfer.id)
        responses[transfer.id] = response
        let now = Date()
        return transfer.with(status: .complianceReview, review: TransferReview(stage: .reviewing, expectedBy: now.addingTimeInterval(86_400), updatedAt: now))
    }

    private func startWaiting(_ id: String) { waiting.insert(id) }
    private func hasResponse(_ id: String) -> Bool { responses[id] != nil }
    private func note(_ id: String, _ status: TransferStatus) { latest[id] = status }
    private func isCancelled(_ id: String) -> Bool { cancelled.contains(id) }

    public nonisolated func updates(for transfer: Transfer) -> AsyncStream<Transfer> {
        let step = step, hold = holdDuration
        return AsyncStream { continuation in
            let task = Task {
                let fails = await self.willFail(transfer.id)
                let euro = transfer.send.euroMinorUnits()

                /// Publishes one status. A cancel that landed meanwhile ends the run with the money returned.
                func emit(_ status: TransferStatus, review: TransferReview? = nil) async -> Bool {
                    if Task.isCancelled { return false }
                    if await self.isCancelled(transfer.id) {
                        continuation.yield(transfer.with(status: .cancelled))
                        return false
                    }
                    await self.note(transfer.id, status)
                    continuation.yield(transfer.with(status: status, review: review))
                    return true
                }
                func review(_ stage: TransferReview.Stage) -> TransferReview {
                    let now = Date()
                    return TransferReview(stage: stage, expectedBy: now.addingTimeInterval(86_400), updatedAt: now)
                }

                try? await Task.sleep(for: step)
                if euro >= Self.reviewThresholdEuro {
                    await self.startWaiting(transfer.id)
                    guard await emit(.complianceReview, review: review(.needsInformation(.sourceOfFunds))) else { continuation.finish(); return }
                    while !(await self.hasResponse(transfer.id)) {
                        if Task.isCancelled { continuation.finish(); return }
                        if await self.isCancelled(transfer.id) { _ = await emit(.complianceReview); continuation.finish(); return }
                        try? await Task.sleep(for: .milliseconds(100))
                    }
                    guard await emit(.complianceReview, review: review(.reviewing)) else { continuation.finish(); return }
                    try? await Task.sleep(for: hold)
                    if euro >= Self.declineThresholdEuro {
                        _ = await emit(.refunded)
                        continuation.finish()
                        return
                    }
                } else {
                    guard await emit(.complianceReview, review: review(.checking)) else { continuation.finish(); return }
                }
                let rest: [TransferStatus] = [.payInPending, .payInSettled, .payoutPending, fails ? .refunded : .completed]
                for status in rest {
                    try? await Task.sleep(for: step)
                    guard await emit(status) else { break }
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    private func willFail(_ id: String) -> Bool { failingAccounts[id] ?? false }

    /// "BL-4K7Q9X": short enough to read over a phone call, unambiguous
    /// characters only (no 0/O, 1/I).
    private static func pickupCode() -> String {
        let alphabet = Array("23456789ABCDEFGHJKLMNPQRSTUVWXYZ")
        return "BL-" + String((0..<6).map { _ in alphabet.randomElement()! })
    }
}
