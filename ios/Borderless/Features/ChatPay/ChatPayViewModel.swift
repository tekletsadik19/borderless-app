import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class ChatPayListViewModel {
    private(set) var threads: [ChatPayThread] = []
    private(set) var isLoading = true
    private let client: any ChatPayClient

    init(client: any ChatPayClient) { self.client = client }

    func load() async {
        threads = (try? await client.threads()) ?? []
        isLoading = false
    }
}

@MainActor @Observable
final class ChatPayThreadViewModel {
    private(set) var thread: ChatPayThread?
    var draft = ""
    private let client: any ChatPayClient
    private let transfers: any TransfersClient
    let recipientID: String

    /// Transfers referenced by a card, kept live so the card never goes stale (#37).
    private(set) var liveTransfers: [String: Transfer] = [:]
    private var watchers: [String: Task<Void, Never>] = [:]

    init(client: any ChatPayClient, transfers: any TransfersClient, recipientID: String) {
        self.client = client
        self.transfers = transfers
        self.recipientID = recipientID
    }

    private(set) var recipientIsTyping = false

    var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    func load() async {
        thread = try? await client.thread(for: recipientID)
        watchLiveCards()
    }

    /// Shows the bubble the instant it's tapped, so sending never feels like
    /// nothing happened; a typing indicator covers the wait for the reply,
    /// the same pattern as support chat.
    func sendDraft() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, var thread else { return }
        draft = ""
        let id = UUID().uuidString
        thread.messages.append(.text(ChatPayText(id: id, body: text, isMine: true)))
        self.thread = thread
        recipientIsTyping = true
        try? await client.send(text, threadID: thread.id, id: id)
        recipientIsTyping = false
        await load()
    }

    /// A card only needs a live watch while its transfer is still moving.
    /// `updates(for:)` starts a fresh simulated run, so a card polls the
    /// shared history instead of subscribing to it directly.
    private func watchLiveCards() {
        guard let thread else { return }
        for message in thread.messages {
            guard case .transferCard(let card) = message, watchers[card.transferID] == nil else { continue }
            watchers[card.transferID] = Task { [weak self] in
                guard let self else { return }
                while !Task.isCancelled {
                    guard let found = try? await self.transfers.history().first(where: { $0.id == card.transferID }) else { return }
                    await MainActor.run { self.liveTransfers[card.transferID] = found }
                    if found.status.isTerminal { return }
                    try? await Task.sleep(for: .milliseconds(800))
                }
            }
        }
    }

    func stopWatching() { for (_, task) in watchers { task.cancel() }; watchers.removeAll() }

    /// Declining, or approving without opening Send, both just record the
    /// answer; approving into Send happens in the view, since only it can
    /// open that flow.
    func respond(to request: ChatPayMoneyRequest, approve: Bool, reason: String? = nil) async {
        try? await client.respond(to: request.id, recipientID: recipientID, approve: approve, reason: reason)
        await load()
    }

    func requestMoney(amount: Money, purpose: TransferPurpose) async {
        try? await client.requestMoney(amount: amount, purpose: purpose, recipientID: recipientID, key: UUID().uuidString)
        await load()
    }
}
