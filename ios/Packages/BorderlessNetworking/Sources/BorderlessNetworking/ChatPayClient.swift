import Foundation

/// A message inside a recipient thread (#32/#36). Every later wave (live
/// transfer cards #37, money requests #38, bill photos/voice #39) is one
/// more case here, so the thread UI never has to change shape.
public enum ChatPayMessage: Equatable, Identifiable, Sendable {
    case text(ChatPayText)
    case transferCard(ChatPayTransferCard)
    case moneyRequest(ChatPayMoneyRequest)

    public var id: String {
        switch self {
        case .text(let m): m.id
        case .transferCard(let m): m.id
        case .moneyRequest(let m): m.id
        }
    }

    public var sentAt: Date {
        switch self {
        case .text(let m): m.sentAt
        case .transferCard(let m): m.sentAt
        case .moneyRequest(let m): m.sentAt
        }
    }

    public var isMine: Bool {
        switch self {
        case .text(let m): m.isMine
        case .transferCard(let m): m.isMine
        case .moneyRequest(let m): m.isMine
        }
    }
}

public struct ChatPayText: Equatable, Sendable {
    public enum Delivery: Equatable, Sendable { case sending, sent, failed }
    public let id: String
    public let body: String
    public let sentAt: Date
    public let isMine: Bool
    public var delivery: Delivery

    public init(id: String = UUID().uuidString, body: String, sentAt: Date = .now, isMine: Bool, delivery: Delivery = .sent) {
        self.id = id
        self.body = body
        self.sentAt = sentAt
        self.isMine = isMine
        self.delivery = delivery
    }
}

/// A transfer, live in the thread. `status` is read fresh from the transfer
/// each time the thread renders, so the card is never stale (#37).
public struct ChatPayTransferCard: Equatable, Sendable {
    public let id: String
    public let transferID: String
    public let sentAt: Date
    public let isMine: Bool

    public init(id: String = UUID().uuidString, transferID: String, sentAt: Date = .now, isMine: Bool) {
        self.id = id
        self.transferID = transferID
        self.sentAt = sentAt
        self.isMine = isMine
    }
}

/// A specific amount asked for, for a stated reason (#38). `isMine` is true
/// when it's a request *you* sent; a request someone else sent to you starts
/// `.pending` and is answered with `respond(to:_:)`.
public struct ChatPayMoneyRequest: Equatable, Identifiable, Sendable {
    public enum Status: Equatable, Sendable { case pending, approved, declined(reason: String?) }
    public let id: String
    public let requesterName: String
    public let amount: Money
    public let purpose: TransferPurpose
    public let sentAt: Date
    public let isMine: Bool
    public var status: Status

    public init(id: String = UUID().uuidString, requesterName: String, amount: Money, purpose: TransferPurpose, sentAt: Date = .now, isMine: Bool, status: Status = .pending) {
        self.id = id
        self.requesterName = requesterName
        self.amount = amount
        self.purpose = purpose
        self.sentAt = sentAt
        self.isMine = isMine
        self.status = status
    }
}

/// One thread per recipient.
public struct ChatPayThread: Identifiable, Sendable {
    public let id: String
    public let recipientID: String
    public let recipientName: String
    public var messages: [ChatPayMessage]

    public init(id: String, recipientID: String, recipientName: String, messages: [ChatPayMessage]) {
        self.id = id
        self.recipientID = recipientID
        self.recipientName = recipientName
        self.messages = messages
    }
}

public enum ChatPayError: Error, Equatable, Sendable { case network }

public protocol ChatPayClient: Sendable {
    func threads() async throws -> [ChatPayThread]
    func thread(for recipientID: String) async throws -> ChatPayThread
    /// Idempotent per message id, so a retry never duplicates.
    func send(_ text: String, threadID: String, id: String) async throws
    /// Posts a transfer card into the thread for the recipient it was sent to (#37).
    func postTransferCard(transferID: String, recipientID: String) async
    /// Asks a recipient for money (#38). Idempotent per `key`.
    func requestMoney(amount: Money, purpose: TransferPurpose, recipientID: String, key: String) async throws
    /// Approving hands back the request so the caller can open Send prefilled;
    /// nothing is ever sent from here, so approval alone never moves money.
    func respond(to requestID: String, recipientID: String, approve: Bool, reason: String?) async throws
    /// Every request still waiting on an answer, across all threads — what Home's priority slot reads.
    func pendingRequests() async throws -> [PendingMoneyRequest]
}

/// A pending request plus which thread it lives in, for Home's priority slot.
public struct PendingMoneyRequest: Identifiable, Sendable {
    public let recipientID: String
    public let request: ChatPayMoneyRequest
    public var id: String { request.id }
    public init(recipientID: String, request: ChatPayMoneyRequest) {
        self.recipientID = recipientID
        self.request = request
    }
}

/// Simulated `chat` service (#40 swaps this for the real realtime-gateway
/// client behind the same protocol). Polls; not a WebSocket.
public actor StubChatPayClient: ChatPayClient {
    private var byRecipient: [String: ChatPayThread] = [:]
    private var order: [String] = []
    private var applied: Set<String> = []
    private let recipients: [Recipient]

    public init(recipients: [Recipient], seedDemoRequest: Bool = true) {
        self.recipients = recipients
        for recipient in recipients {
            byRecipient[recipient.id] = ChatPayThread(id: "thread-\(recipient.id)", recipientID: recipient.id, recipientName: recipient.displayName, messages: [])
        }
        order = recipients.map(\.id)
        // A believable first thing to see in the demo build: someone asking for help with a bill.
        if seedDemoRequest, let first = recipients.first, var thread = byRecipient[first.id] {
            thread.messages = [.moneyRequest(ChatPayMoneyRequest(
                requesterName: first.displayName, amount: .eur(4_500), purpose: .education,
                sentAt: .now.addingTimeInterval(-3_600), isMine: false))]
            byRecipient[first.id] = thread
        }
    }

    public func threads() async throws -> [ChatPayThread] {
        order.compactMap { byRecipient[$0] }
    }

    public func thread(for recipientID: String) async throws -> ChatPayThread {
        if let existing = byRecipient[recipientID] { return existing }
        guard let recipient = recipients.first(where: { $0.id == recipientID }) else { throw ChatPayError.network }
        let thread = ChatPayThread(id: "thread-\(recipientID)", recipientID: recipientID, recipientName: recipient.displayName, messages: [])
        byRecipient[recipientID] = thread
        order.insert(recipientID, at: 0)
        return thread
    }

    public func send(_ text: String, threadID: String, id: String) async throws {
        guard let recipientID = threadID.split(separator: "-", maxSplits: 1).last.map(String.init),
              var thread = byRecipient[recipientID] else { throw ChatPayError.network }
        guard !thread.messages.contains(where: { $0.id == id }) else { return }
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.text(ChatPayText(id: id, body: text, isMine: true)))
        byRecipient[recipientID] = thread
        promoteToFront(recipientID)
        // A short simulated reply, so a thread never feels dead in the demo build.
        try await Task.sleep(for: .milliseconds(700))
        var after = byRecipient[recipientID]!
        after.messages.append(.text(ChatPayText(body: Self.reply(to: text, name: after.recipientName), isMine: false)))
        byRecipient[recipientID] = after
    }

    public func postTransferCard(transferID: String, recipientID: String) async {
        guard var thread = byRecipient[recipientID] else { return }
        guard !thread.messages.contains(where: { if case .transferCard(let c) = $0 { return c.transferID == transferID } else { return false } }) else { return }
        thread.messages.append(.transferCard(ChatPayTransferCard(transferID: transferID, isMine: true)))
        byRecipient[recipientID] = thread
        promoteToFront(recipientID)
    }

    public func requestMoney(amount: Money, purpose: TransferPurpose, recipientID: String, key: String) async throws {
        guard var thread = byRecipient[recipientID] else { throw ChatPayError.network }
        guard !applied.contains(key) else { return }
        applied.insert(key)
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.moneyRequest(ChatPayMoneyRequest(id: key, requesterName: "You", amount: amount, purpose: purpose, isMine: true)))
        byRecipient[recipientID] = thread
        promoteToFront(recipientID)
    }

    public func respond(to requestID: String, recipientID: String, approve: Bool, reason: String?) async throws {
        guard var thread = byRecipient[recipientID],
              let index = thread.messages.firstIndex(where: { $0.id == requestID }),
              case .moneyRequest(var request) = thread.messages[index] else { throw ChatPayError.network }
        request.status = approve ? .approved : .declined(reason: reason)
        thread.messages[index] = .moneyRequest(request)
        byRecipient[recipientID] = thread
    }

    public func pendingRequests() async throws -> [PendingMoneyRequest] {
        byRecipient.values.flatMap { thread in
            thread.messages.compactMap { message -> PendingMoneyRequest? in
                guard case .moneyRequest(let request) = message, !request.isMine, request.status == .pending else { return nil }
                return PendingMoneyRequest(recipientID: thread.recipientID, request: request)
            }
        }.sorted { $0.request.sentAt < $1.request.sentAt }
    }

    private func promoteToFront(_ recipientID: String) {
        order.removeAll { $0 == recipientID }
        order.insert(recipientID, at: 0)
    }

    private static func replies(_ name: String) -> [String] {
        ["Thank you so much!", "Got it, \(name.isEmpty ? "" : "")I'll let you know when it arrives.", "Selam! Received your message.", "Beka, noted."]
    }

    private static func reply(to text: String, name: String) -> String {
        replies(name)[abs(text.hashValue) % replies(name).count]
    }
}
