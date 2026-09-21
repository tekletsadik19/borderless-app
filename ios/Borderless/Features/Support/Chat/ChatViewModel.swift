import BorderlessNetworking
import Foundation
import Observation

/// Keeps the conversation across launches. Behind a protocol so tests stay in memory.
protocol ChatStore: Sendable {
    func load() -> [ChatMessage]
    func save(_ messages: [ChatMessage])
}

struct DefaultsChatStore: ChatStore {
    static let key = "support.chat.messages"
    var defaults: UserDefaults = .standard

    func load() -> [ChatMessage] {
        guard let data = defaults.data(forKey: Self.key) else { return [] }
        return (try? JSONDecoder().decode([ChatMessage].self, from: data)) ?? []
    }

    func save(_ messages: [ChatMessage]) {
        defaults.set(try? JSONEncoder().encode(messages), forKey: Self.key)
    }
}

final class MemoryChatStore: ChatStore, @unchecked Sendable {
    private var messages: [ChatMessage] = []
    func load() -> [ChatMessage] { messages }
    func save(_ messages: [ChatMessage]) { self.messages = messages }
}

@MainActor @Observable
final class ChatViewModel {
    private(set) var messages: [ChatMessage]
    private(set) var agentIsTyping = false
    var draft = ""
    /// Set when the chat was opened from a transfer; every message carries it.
    let transferID: String?
    let transferSummary: String?

    private let client: any ChatClient
    private let store: any ChatStore

    /// Shown at all times: the sender always knows how long to expect.
    static let responseTime = "A person usually replies within 5 minutes, 8am to 10pm."

    init(client: any ChatClient = StubChatClient(), store: any ChatStore = DefaultsChatStore(), transferID: String? = nil, transferSummary: String? = nil) {
        self.client = client
        self.store = store
        self.transferID = transferID
        self.transferSummary = transferSummary
        var saved = store.load()
        if saved.isEmpty { saved = [ChatMessage(sender: .agent, text: StubChatClient.greeting)] }
        messages = saved
    }

    /// "About your transfer to Mom · €200", shown under the title.
    static func summary(of transfer: Transfer) -> String {
        "About your transfer to \(transfer.recipientName) · \(transfer.send.formatted(in: .current))"
    }

    var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    func sendDraft() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        draft = ""
        let message = ChatMessage(sender: .user, text: text, delivery: .sending, transferID: transferID)
        messages.append(message)
        await deliver(message)
    }

    func retry(_ message: ChatMessage) async {
        guard let index = messages.firstIndex(where: { $0.id == message.id }), messages[index].delivery == .failed else { return }
        messages[index].delivery = .sending
        await deliver(messages[index])
    }

    private func deliver(_ message: ChatMessage) async {
        do {
            try await client.send(message.text, transferID: message.transferID, key: message.id)
            mark(message.id, .sent)
        } catch {
            mark(message.id, .failed)
            return
        }
        agentIsTyping = true
        let reply = await client.reply(to: message.text, transferID: message.transferID)
        agentIsTyping = false
        messages.append(reply)
        store.save(messages)
    }

    private func mark(_ id: String, _ delivery: ChatMessage.Delivery) {
        guard let index = messages.firstIndex(where: { $0.id == id }) else { return }
        messages[index].delivery = delivery
        store.save(messages)
    }
}
