import Foundation

/// One line in the support conversation (#17).
public struct ChatMessage: Codable, Equatable, Identifiable, Sendable {
    public enum Sender: String, Codable, Sendable { case user, agent }
    public enum Delivery: String, Codable, Sendable { case sending, sent, failed }

    public let id: String
    public let sender: Sender
    public let text: String
    public let sentAt: Date
    public var delivery: Delivery
    /// The transfer this message is about, so the agent sees which one.
    public let transferID: String?

    public init(id: String = UUID().uuidString, sender: Sender, text: String, sentAt: Date = .now, delivery: Delivery = .sent, transferID: String? = nil) {
        self.id = id
        self.sender = sender
        self.text = text
        self.sentAt = sentAt
        self.delivery = delivery
        self.transferID = transferID
    }
}

public enum ChatError: Error, Equatable, Sendable { case network }

public protocol ChatClient: Sendable {
    /// Delivers a message. Idempotent per `key`, so a retry never duplicates it.
    func send(_ text: String, transferID: String?, key: String) async throws
    /// The person's answer. The demo build scripts it; the real one is pushed.
    func reply(to text: String, transferID: String?) async -> ChatMessage
}

/// Simulated support desk. `failures` makes the first N sends throw, for retry tests.
public actor StubChatClient: ChatClient {
    private var remainingFailures: Int
    private var delivered: Set<String> = []
    private let latency: Duration

    public init(failures: Int = 0, latency: Duration = .milliseconds(900)) {
        remainingFailures = failures
        self.latency = latency
    }

    public func send(_ text: String, transferID: String?, key: String) async throws {
        try await Task.sleep(for: latency / 3)
        if remainingFailures > 0 { remainingFailures -= 1; throw ChatError.network }
        delivered.insert(key)
    }

    public func reply(to text: String, transferID: String?) async -> ChatMessage {
        try? await Task.sleep(for: latency * 2)
        let about = transferID.map { " I can see the transfer you're asking about (ref \(String($0.prefix(8)).uppercased()))." } ?? ""
        return ChatMessage(sender: .agent, text: "Thanks for telling me.\(about) I'm looking into it now and will write back here.", transferID: transferID)
    }

    public static let greeting = "Selam, I'm Hana from Borderless support. You're talking to a person. What can I help with?"
}
