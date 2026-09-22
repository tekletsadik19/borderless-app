import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class ChatPayListViewModel {
    private(set) var threads: [ChatPayThread] = []
    private(set) var isLoading = true
    let recipients: [Recipient]
    private let client: any ChatPayClient

    init(client: any ChatPayClient, recipients: [Recipient] = []) {
        self.client = client
        self.recipients = recipients
    }

    func load() async {
        threads = (try? await client.threads()) ?? []
        isLoading = false
    }

    /// #39: a family group thread. Idempotent per call (a fresh key each time),
    /// so tapping "Create" twice just returns the thread already made.
    func createGroup(name: String?, participantIDs: [String]) async -> ChatPayThread? {
        guard let thread = try? await client.createGroup(name: name, participantIDs: participantIDs, key: UUID().uuidString) else { return nil }
        await load()
        return thread
    }
}

/// Where a thread came from: tapping a saved recipient always means their
/// 1:1 thread; opening one from the list (including a group) means the
/// thread's own id.
enum ChatPayOrigin: Equatable {
    case recipient(String)
    case thread(String)
}

@MainActor @Observable
final class ChatPayThreadViewModel {
    private(set) var thread: ChatPayThread?
    var draft = ""
    private let client: any ChatPayClient
    private let transfers: any TransfersClient
    let bills: any BillPayClient
    private let origin: ChatPayOrigin

    /// Only a 1:1 thread has a single other person to request money from or
    /// answer a request from; a group has none of that.
    var recipientID: String? {
        if case .recipient(let id) = origin { return id }
        return thread?.recipientID
    }

    /// Transfers referenced by a card, kept live so the card never goes stale (#37).
    private(set) var liveTransfers: [String: Transfer] = [:]
    private var watchers: [String: Task<Void, Never>] = [:]

    init(client: any ChatPayClient, transfers: any TransfersClient, bills: any BillPayClient = StubBillPayClient(), recipientID: String) {
        self.client = client
        self.transfers = transfers
        self.bills = bills
        self.origin = .recipient(recipientID)
    }

    init(client: any ChatPayClient, transfers: any TransfersClient, bills: any BillPayClient = StubBillPayClient(), threadID: String) {
        self.client = client
        self.transfers = transfers
        self.bills = bills
        self.origin = .thread(threadID)
    }

    private(set) var recipientIsTyping = false

    var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    func load() async {
        switch origin {
        case .recipient(let id): thread = try? await client.thread(for: id)
        case .thread(let id): thread = try? await client.thread(id: id)
        }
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
        guard let recipientID else { return }
        try? await client.respond(to: request.id, recipientID: recipientID, approve: approve, reason: reason)
        await load()
    }

    func requestMoney(amount: Money, purpose: TransferPurpose) async {
        guard let recipientID else { return }
        try? await client.requestMoney(amount: amount, purpose: purpose, recipientID: recipientID, key: UUID().uuidString)
        await load()
    }

    /// #39: no camera partner in the demo build, so attaching is simulated;
    /// turning it into money still runs through the real #30 bill-pay flow.
    func attachBillPhoto() async {
        guard let thread else { return }
        try? await client.attachBillPhoto(threadID: thread.id, key: UUID().uuidString)
        await load()
    }

    func payBillPhoto(_ photo: ChatPayBillPhoto, biller: Biller, reference: String, confirmedName: String, quote: BillQuote) async -> BillReceipt? {
        guard let thread, let receipt = try? await bills.pay(biller: biller, reference: reference, confirmedName: confirmedName, quote: quote, key: photo.id) else { return nil }
        try? await client.markBillPhotoPaid(messageID: photo.id, threadID: thread.id, reference: receipt.reference)
        await load()
        return receipt
    }

    func attachVoiceNote(fileURL: URL, duration: TimeInterval) async {
        guard let thread else { return }
        try? await client.attachVoiceNote(threadID: thread.id, fileURL: fileURL, duration: duration, key: UUID().uuidString)
        await load()
    }
}
