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

    var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    func load() async {
        thread = try? await client.thread(for: recipientID)
        watchLiveCards()
    }

    func sendDraft() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, let threadID = thread?.id else { return }
        draft = ""
        try? await client.send(text, threadID: threadID, id: UUID().uuidString)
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
}
