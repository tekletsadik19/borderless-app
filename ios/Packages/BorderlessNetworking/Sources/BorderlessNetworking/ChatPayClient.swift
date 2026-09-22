import Foundation

/// A message inside a recipient thread (#32/#36). Every later wave (live
/// transfer cards #37, money requests #38, bill photos/voice #39) is one
/// more case here, so the thread UI never has to change shape.
public enum ChatPayMessage: Equatable, Identifiable, Sendable {
    case text(ChatPayText)
    case transferCard(ChatPayTransferCard)

    public var id: String {
        switch self {
        case .text(let m): m.id
        case .transferCard(let m): m.id
        }
    }

    public var sentAt: Date {
        switch self {
        case .text(let m): m.sentAt
        case .transferCard(let m): m.sentAt
        }
    }

    public var isMine: Bool {
        switch self {
        case .text(let m): m.isMine
        case .transferCard(let m): m.isMine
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
}

/// Simulated `chat` service (#40 swaps this for the real realtime-gateway
/// client behind the same protocol). Polls; not a WebSocket.
public actor StubChatPayClient: ChatPayClient {
    private var byRecipient: [String: ChatPayThread] = [:]
    private var order: [String] = []
    private let recipients: [Recipient]

    public init(recipients: [Recipient]) {
        self.recipients = recipients
        for recipient in recipients {
            byRecipient[recipient.id] = ChatPayThread(id: "thread-\(recipient.id)", recipientID: recipient.id, recipientName: recipient.displayName, messages: [])
        }
        order = recipients.map(\.id)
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
