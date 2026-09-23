import Foundation

/// A message inside a thread (#32/#36-#39): text, a live transfer, a money
/// request, a bill photo, or a voice note. Every wave is one more case here,
/// so the thread UI never has to change shape.
public enum ChatPayMessage: Equatable, Identifiable, Sendable, Codable {
    case text(ChatPayText)
    case transferCard(ChatPayTransferCard)
    case moneyRequest(ChatPayMoneyRequest)
    case billPhoto(ChatPayBillPhoto)
    case voiceNote(ChatPayVoiceNote)

    public var id: String {
        switch self {
        case .text(let m): m.id
        case .transferCard(let m): m.id
        case .moneyRequest(let m): m.id
        case .billPhoto(let m): m.id
        case .voiceNote(let m): m.id
        }
    }

    public var sentAt: Date {
        switch self {
        case .text(let m): m.sentAt
        case .transferCard(let m): m.sentAt
        case .moneyRequest(let m): m.sentAt
        case .billPhoto(let m): m.sentAt
        case .voiceNote(let m): m.sentAt
        }
    }

    public var isMine: Bool {
        switch self {
        case .text(let m): m.isMine
        case .transferCard(let m): m.isMine
        case .moneyRequest(let m): m.isMine
        case .billPhoto(let m): m.isMine
        case .voiceNote(let m): m.isMine
        }
    }

    /// Who sent it, for a group thread. Nil in a 1:1 thread (the header
    /// already says who the other person is) and for anything `isMine`.
    public var senderName: String? {
        switch self {
        case .text(let m): m.senderName
        case .transferCard: nil
        case .moneyRequest: nil
        case .billPhoto(let m): m.senderName
        case .voiceNote(let m): m.senderName
        }
    }
}

public struct ChatPayText: Equatable, Sendable, Codable {
    public enum Delivery: Equatable, Sendable, Codable { case sending, sent, failed }
    public let id: String
    public let body: String
    public let sentAt: Date
    public let isMine: Bool
    public var delivery: Delivery
    public let senderName: String?

    public init(id: String = UUID().uuidString, body: String, sentAt: Date = .now, isMine: Bool, delivery: Delivery = .sent, senderName: String? = nil) {
        self.id = id
        self.body = body
        self.sentAt = sentAt
        self.isMine = isMine
        self.delivery = delivery
        self.senderName = senderName
    }
}

/// A transfer, live in the thread. `status` is read fresh from the transfer
/// each time the thread renders, so the card is never stale (#37).
public struct ChatPayTransferCard: Equatable, Sendable, Codable {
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
public struct ChatPayMoneyRequest: Equatable, Identifiable, Sendable, Codable {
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

/// A photo of a bill, on its way to becoming a payable item (#39). The demo
/// build has no camera/OCR partner behind it, so attaching one is simulated;
/// turning it into money still runs through the real #30 bill-pay flow.
public struct ChatPayBillPhoto: Equatable, Identifiable, Sendable, Codable {
    public enum Status: Equatable, Sendable { case attached, paid(reference: String) }
    public let id: String
    public let filename: String
    public let sentAt: Date
    public let isMine: Bool
    public let senderName: String?
    public var status: Status

    public init(id: String = UUID().uuidString, filename: String, sentAt: Date = .now, isMine: Bool, senderName: String? = nil, status: Status = .attached) {
        self.id = id
        self.filename = filename
        self.sentAt = sentAt
        self.isMine = isMine
        self.senderName = senderName
        self.status = status
    }
}

/// A recorded voice note (#39): a real recording via the microphone, played
/// back in place — this needs no partner behind it, unlike bill photos.
public struct ChatPayVoiceNote: Equatable, Identifiable, Sendable, Codable {
    public let id: String
    public let fileURL: URL
    public let duration: TimeInterval
    public let sentAt: Date
    public let isMine: Bool
    public let senderName: String?

    public init(id: String = UUID().uuidString, fileURL: URL, duration: TimeInterval, sentAt: Date = .now, isMine: Bool, senderName: String? = nil) {
        self.id = id
        self.fileURL = fileURL
        self.duration = duration
        self.sentAt = sentAt
        self.isMine = isMine
        self.senderName = senderName
    }
}

/// One thread: a 1:1 conversation with a recipient, or a family group of
/// several (#39). `participantIDs.count > 1` is what makes it a group.
public struct ChatPayThread: Identifiable, Sendable, Codable {
    public let id: String
    public let participantIDs: [String]
    public let participantNames: [String]
    /// A chosen name for a group; a 1:1 thread has none, it's just the person.
    public let groupName: String?
    public var messages: [ChatPayMessage]

    public init(id: String, participantIDs: [String], participantNames: [String], groupName: String? = nil, messages: [ChatPayMessage]) {
        self.id = id
        self.participantIDs = participantIDs
        self.participantNames = participantNames
        self.groupName = groupName
        self.messages = messages
    }

    public var isGroup: Bool { participantIDs.count > 1 }
    public var displayName: String { groupName ?? participantNames.joined(separator: ", ") }
    /// The 1:1 partner's id, for the callers that only ever deal in single recipients.
    public var recipientID: String? { isGroup ? nil : participantIDs.first }
}

public enum ChatPayError: Error, Equatable, Sendable { case network, notFound }

public protocol ChatPayClient: Sendable {
    func threads() async throws -> [ChatPayThread]
    /// The 1:1 thread with this person, created on first contact.
    func thread(for recipientID: String) async throws -> ChatPayThread
    func thread(id: String) async throws -> ChatPayThread
    /// A family group thread (#39). Idempotent per `key`.
    func createGroup(name: String?, participantIDs: [String], key: String) async throws -> ChatPayThread
    /// Idempotent per message id, so a retry never duplicates.
    func send(_ text: String, threadID: String, id: String) async throws
    /// Posts a transfer card into the thread for the recipient it was sent to (#37).
    func postTransferCard(transferID: String, recipientID: String) async
    /// Attaches a simulated bill photo to a thread (#39). Idempotent per `key`.
    func attachBillPhoto(threadID: String, key: String) async throws
    /// Marks a bill photo as paid once it's gone through the real #30 flow.
    func markBillPhotoPaid(messageID: String, threadID: String, reference: String) async throws
    /// Attaches a recorded voice note (#39). Idempotent per `key`.
    func attachVoiceNote(threadID: String, fileURL: URL, duration: TimeInterval, key: String) async throws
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
    private var byThreadID: [String: ChatPayThread] = [:]
    private var order: [String] = []
    private var applied: Set<String> = []
    private let recipients: [Recipient]

    public init(recipients: [Recipient], seedDemoRequest: Bool = true) {
        self.recipients = recipients
        for recipient in recipients {
            let tid = Self.oneToOneID(recipient.id)
            byThreadID[tid] = ChatPayThread(id: tid, participantIDs: [recipient.id], participantNames: [recipient.displayName], messages: [])
        }
        order = recipients.map { Self.oneToOneID($0.id) }
        // A believable first thing to see in the demo build: someone asking for help with a bill.
        if seedDemoRequest, let first = recipients.first {
            let tid = Self.oneToOneID(first.id)
            var thread = byThreadID[tid]!
            thread.messages = [.moneyRequest(ChatPayMoneyRequest(
                requesterName: first.displayName, amount: .eur(4_500), purpose: .education,
                sentAt: .now.addingTimeInterval(-3_600), isMine: false))]
            byThreadID[tid] = thread
        }
    }

    private static func oneToOneID(_ recipientID: String) -> String { "thread-\(recipientID)" }

    public func threads() async throws -> [ChatPayThread] {
        order.compactMap { byThreadID[$0] }
    }

    public func thread(for recipientID: String) async throws -> ChatPayThread {
        let tid = Self.oneToOneID(recipientID)
        if let existing = byThreadID[tid] { return existing }
        guard let recipient = recipients.first(where: { $0.id == recipientID }) else { throw ChatPayError.network }
        let thread = ChatPayThread(id: tid, participantIDs: [recipientID], participantNames: [recipient.displayName], messages: [])
        byThreadID[tid] = thread
        order.insert(tid, at: 0)
        return thread
    }

    public func thread(id: String) async throws -> ChatPayThread {
        guard let thread = byThreadID[id] else { throw ChatPayError.notFound }
        return thread
    }

    public func createGroup(name: String?, participantIDs: [String], key: String) async throws -> ChatPayThread {
        let tid = "group-\(key)"
        if let existing = byThreadID[tid] { return existing }
        let names = participantIDs.compactMap { id in recipients.first { $0.id == id }?.displayName }
        let thread = ChatPayThread(id: tid, participantIDs: participantIDs, participantNames: names, groupName: name, messages: [])
        byThreadID[tid] = thread
        order.insert(tid, at: 0)
        return thread
    }

    public func send(_ text: String, threadID: String, id: String) async throws {
        guard var thread = byThreadID[threadID] else { throw ChatPayError.network }
        guard !thread.messages.contains(where: { $0.id == id }) else { return }
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.text(ChatPayText(id: id, body: text, isMine: true)))
        byThreadID[threadID] = thread
        promoteToFront(threadID)
        // A short simulated reply, so a thread never feels dead in the demo build.
        // In a group, a different member answers each time.
        try await Task.sleep(for: .milliseconds(700))
        var after = byThreadID[threadID]!
        let replier = after.isGroup ? after.participantNames.randomElement() : after.participantNames.first
        after.messages.append(.text(ChatPayText(body: Self.reply(to: text, name: replier ?? ""), isMine: false, senderName: after.isGroup ? replier : nil)))
        byThreadID[threadID] = after
    }

    public func postTransferCard(transferID: String, recipientID: String) async {
        let tid = Self.oneToOneID(recipientID)
        guard var thread = byThreadID[tid] else { return }
        guard !thread.messages.contains(where: { if case .transferCard(let c) = $0 { return c.transferID == transferID } else { return false } }) else { return }
        thread.messages.append(.transferCard(ChatPayTransferCard(transferID: transferID, isMine: true)))
        byThreadID[tid] = thread
        promoteToFront(tid)
    }

    public func attachBillPhoto(threadID: String, key: String) async throws {
        guard var thread = byThreadID[threadID] else { throw ChatPayError.network }
        guard !applied.contains(key) else { return }
        applied.insert(key)
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.billPhoto(ChatPayBillPhoto(id: key, filename: "IMG_\(String(format: "%04d", (abs(key.hashValue) % 9000) + 1000)).jpg", isMine: true)))
        byThreadID[threadID] = thread
        promoteToFront(threadID)
    }

    public func markBillPhotoPaid(messageID: String, threadID: String, reference: String) async throws {
        guard var thread = byThreadID[threadID],
              let index = thread.messages.firstIndex(where: { $0.id == messageID }),
              case .billPhoto(var photo) = thread.messages[index] else { throw ChatPayError.notFound }
        photo.status = .paid(reference: reference)
        thread.messages[index] = .billPhoto(photo)
        byThreadID[threadID] = thread
    }

    public func attachVoiceNote(threadID: String, fileURL: URL, duration: TimeInterval, key: String) async throws {
        guard var thread = byThreadID[threadID] else { throw ChatPayError.network }
        guard !applied.contains(key) else { return }
        applied.insert(key)
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.voiceNote(ChatPayVoiceNote(id: key, fileURL: fileURL, duration: duration, isMine: true)))
        byThreadID[threadID] = thread
        promoteToFront(threadID)
    }

    public func requestMoney(amount: Money, purpose: TransferPurpose, recipientID: String, key: String) async throws {
        let tid = Self.oneToOneID(recipientID)
        guard var thread = byThreadID[tid] else { throw ChatPayError.network }
        guard !applied.contains(key) else { return }
        applied.insert(key)
        try await Task.sleep(for: .milliseconds(300))
        thread.messages.append(.moneyRequest(ChatPayMoneyRequest(id: key, requesterName: "You", amount: amount, purpose: purpose, isMine: true)))
        byThreadID[tid] = thread
        promoteToFront(tid)
    }

    public func respond(to requestID: String, recipientID: String, approve: Bool, reason: String?) async throws {
        let tid = Self.oneToOneID(recipientID)
        guard var thread = byThreadID[tid],
              let index = thread.messages.firstIndex(where: { $0.id == requestID }),
              case .moneyRequest(var request) = thread.messages[index] else { throw ChatPayError.network }
        request.status = approve ? .approved : .declined(reason: reason)
        thread.messages[index] = .moneyRequest(request)
        byThreadID[tid] = thread
    }

    public func pendingRequests() async throws -> [PendingMoneyRequest] {
        byThreadID.values.compactMap { thread -> [PendingMoneyRequest]? in
            guard let recipientID = thread.recipientID else { return nil }
            return thread.messages.compactMap { message -> PendingMoneyRequest? in
                guard case .moneyRequest(let request) = message, !request.isMine, request.status == .pending else { return nil }
                return PendingMoneyRequest(recipientID: recipientID, request: request)
            }
        }.flatMap { $0 }.sorted { $0.request.sentAt < $1.request.sentAt }
    }

    private func promoteToFront(_ threadID: String) {
        order.removeAll { $0 == threadID }
        order.insert(threadID, at: 0)
    }

    private static func replies(_ name: String) -> [String] {
        ["Thank you so much!", "Got it, \(name.isEmpty ? "" : "")I'll let you know when it arrives.", "Selam! Received your message.", "Beka, noted."]
    }

    private static func reply(to text: String, name: String) -> String {
        replies(name)[abs(text.hashValue) % replies(name).count]
    }
}

// MARK: - Wire codecs for the associated-value enums

extension ChatPayMoneyRequest.Status: Codable {
    private enum Kind: String, Codable { case pending, approved, declined }
    private struct Box: Codable { let kind: Kind; let reason: String? }

    public init(from decoder: Decoder) throws {
        let box = try Box(from: decoder)
        switch box.kind {
        case .pending: self = .pending
        case .approved: self = .approved
        case .declined: self = .declined(reason: box.reason)
        }
    }

    public func encode(to encoder: Encoder) throws {
        switch self {
        case .pending: try Box(kind: .pending, reason: nil).encode(to: encoder)
        case .approved: try Box(kind: .approved, reason: nil).encode(to: encoder)
        case .declined(let reason): try Box(kind: .declined, reason: reason).encode(to: encoder)
        }
    }
}

extension ChatPayBillPhoto.Status: Codable {
    private enum Kind: String, Codable { case attached, paid }
    private struct Box: Codable { let kind: Kind; let reference: String? }

    public init(from decoder: Decoder) throws {
        let box = try Box(from: decoder)
        switch box.kind {
        case .attached: self = .attached
        case .paid: self = .paid(reference: box.reference ?? "")
        }
    }

    public func encode(to encoder: Encoder) throws {
        switch self {
        case .attached: try Box(kind: .attached, reference: nil).encode(to: encoder)
        case .paid(let reference): try Box(kind: .paid, reference: reference).encode(to: encoder)
        }
    }
}

extension ChatPayMessage {
    private enum Kind: String, Codable { case text, transferCard, moneyRequest, billPhoto, voiceNote }
    private enum CodingKeys: String, CodingKey { case kind, text, transferCard, moneyRequest, billPhoto, voiceNote }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        switch try container.decode(Kind.self, forKey: .kind) {
        case .text: self = .text(try container.decode(ChatPayText.self, forKey: .text))
        case .transferCard: self = .transferCard(try container.decode(ChatPayTransferCard.self, forKey: .transferCard))
        case .moneyRequest: self = .moneyRequest(try container.decode(ChatPayMoneyRequest.self, forKey: .moneyRequest))
        case .billPhoto: self = .billPhoto(try container.decode(ChatPayBillPhoto.self, forKey: .billPhoto))
        case .voiceNote: self = .voiceNote(try container.decode(ChatPayVoiceNote.self, forKey: .voiceNote))
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case .text(let m): try container.encode(Kind.text, forKey: .kind); try container.encode(m, forKey: .text)
        case .transferCard(let m): try container.encode(Kind.transferCard, forKey: .kind); try container.encode(m, forKey: .transferCard)
        case .moneyRequest(let m): try container.encode(Kind.moneyRequest, forKey: .kind); try container.encode(m, forKey: .moneyRequest)
        case .billPhoto(let m): try container.encode(Kind.billPhoto, forKey: .kind); try container.encode(m, forKey: .billPhoto)
        case .voiceNote(let m): try container.encode(Kind.voiceNote, forKey: .kind); try container.encode(m, forKey: .voiceNote)
        }
    }
}
