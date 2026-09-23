import Foundation

/// Talks to the real `chat` + `realtime-gateway` services (#40): REST for
/// requests that need a response (send, pay, respond), the socket only for
/// push — a new message arriving from someone else. Reads come from a local
/// cache kept current by both, so the UI never waits on a round trip just to
/// redraw a thread it already has.
///
/// Not wired into the app yet: `SendDependencies.stubs()` still defaults to
/// `StubChatPayClient`, the same way #24's real pay-in stays behind the
/// simulator adapter until its partner is signed. Point `baseURL` /
/// `socketURL` at a live gateway and swap the one line in `SendDependencies`
/// to switch over.
public actor WebSocketChatPayClient: ChatPayClient {
    private let baseURL: URL
    private let session: URLSession
    private let tokenProvider: @Sendable () async -> String?
    private let transport: RealtimeGatewayTransport
    private var cache: [String: ChatPayThread] = [:]
    private var order: [String] = []
    private var listenTask: Task<Void, Never>?

    public init(
        baseURL: URL,
        socketURL: URL,
        tokenProvider: @escaping @Sendable () async -> String? = { nil },
        session: URLSession = .shared,
        factory: any WebSocketConnectionFactory = URLSessionWebSocketFactory()
    ) {
        self.baseURL = baseURL
        self.session = session
        self.tokenProvider = tokenProvider
        self.transport = RealtimeGatewayTransport(url: socketURL, tokenProvider: tokenProvider, factory: factory)
        listenTask = nil
        Task { await self.startListening() }
    }

    private func startListening() async {
        for await event in await transport.events() {
            switch event {
            case .messageCreated(let threadID, let message):
                apply(message, to: threadID)
            case .pong:
                break
            }
        }
    }

    private func apply(_ message: ChatPayMessage, to threadID: String) {
        guard var thread = cache[threadID] else { return }
        guard !thread.messages.contains(where: { $0.id == message.id }) else { return }
        thread.messages.append(message)
        cache[threadID] = thread
        order.removeAll { $0 == threadID }
        order.insert(threadID, at: 0)
    }

    // MARK: ChatPayClient

    public func threads() async throws -> [ChatPayThread] {
        let fetched: [ChatPayThread] = try await get("/threads")
        for thread in fetched where cache[thread.id] == nil { cache[thread.id] = thread }
        order = fetched.map(\.id)
        return order.compactMap { cache[$0] }
    }

    public func thread(for recipientID: String) async throws -> ChatPayThread {
        let thread: ChatPayThread = try await get("/threads/by-recipient/\(recipientID)")
        cache[thread.id] = thread
        return thread
    }

    public func thread(id: String) async throws -> ChatPayThread {
        if let cached = cache[id] { return cached }
        let thread: ChatPayThread = try await get("/threads/\(id)")
        cache[id] = thread
        return thread
    }

    public func createGroup(name: String?, participantIDs: [String], key: String) async throws -> ChatPayThread {
        struct Body: Encodable { let name: String?; let participantIDs: [String]; let idempotencyKey: String }
        let thread: ChatPayThread = try await post("/threads/groups", body: Body(name: name, participantIDs: participantIDs, idempotencyKey: key))
        cache[thread.id] = thread
        return thread
    }

    public func send(_ text: String, threadID: String, id: String) async throws {
        struct Body: Encodable { let body: String; let messageID: String }
        let message: ChatPayMessage = try await post("/threads/\(threadID)/messages", body: Body(body: text, messageID: id))
        apply(message, to: threadID)
    }

    public func postTransferCard(transferID: String, recipientID: String) async {
        struct Body: Encodable { let transferID: String }
        _ = try? await post("/threads/by-recipient/\(recipientID)/transfer-cards", body: Body(transferID: transferID)) as ChatPayMessage?
    }

    public func attachBillPhoto(threadID: String, key: String) async throws {
        struct Body: Encodable { let idempotencyKey: String }
        let message: ChatPayMessage = try await post("/threads/\(threadID)/bill-photos", body: Body(idempotencyKey: key))
        apply(message, to: threadID)
    }

    public func markBillPhotoPaid(messageID: String, threadID: String, reference: String) async throws {
        struct Body: Encodable { let reference: String }
        try await put("/threads/\(threadID)/bill-photos/\(messageID)/paid", body: Body(reference: reference))
        guard var thread = cache[threadID], let index = thread.messages.firstIndex(where: { $0.id == messageID }),
              case .billPhoto(var photo) = thread.messages[index] else { return }
        photo.status = .paid(reference: reference)
        thread.messages[index] = .billPhoto(photo)
        cache[threadID] = thread
    }

    public func attachVoiceNote(threadID: String, fileURL: URL, duration: TimeInterval, key: String) async throws {
        // A real client would multipart-upload the audio file first and send
        // the resulting URL; the shape of that call is the partner's to set.
        struct Body: Encodable { let duration: TimeInterval; let idempotencyKey: String }
        let message: ChatPayMessage = try await post("/threads/\(threadID)/voice-notes", body: Body(duration: duration, idempotencyKey: key))
        apply(message, to: threadID)
    }

    public func requestMoney(amount: Money, purpose: TransferPurpose, recipientID: String, key: String) async throws {
        struct Body: Encodable { let amount: Money; let purpose: TransferPurpose; let idempotencyKey: String }
        let message: ChatPayMessage = try await post("/threads/by-recipient/\(recipientID)/money-requests", body: Body(amount: amount, purpose: purpose, idempotencyKey: key))
        apply(message, to: "thread-\(recipientID)")
    }

    public func respond(to requestID: String, recipientID: String, approve: Bool, reason: String?) async throws {
        struct Body: Encodable { let approve: Bool; let reason: String? }
        try await put("/money-requests/\(requestID)/response", body: Body(approve: approve, reason: reason))
    }

    public func pendingRequests() async throws -> [PendingMoneyRequest] {
        struct Row: Decodable { let recipientID: String; let request: ChatPayMoneyRequest }
        let rows: [Row] = try await get("/money-requests/pending")
        return rows.map { PendingMoneyRequest(recipientID: $0.recipientID, request: $0.request) }
    }

    // MARK: HTTP

    private func request(_ path: String, method: String) async throws -> URLRequest {
        var request = URLRequest(url: baseURL.appendingPathComponent(path))
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let token = await tokenProvider() { request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        return request
    }

    private func get<T: Decodable>(_ path: String) async throws -> T {
        let (data, response) = try await session.data(for: try await request(path, method: "GET"))
        try Self.checkStatus(response)
        return try JSONDecoder.realtime.decode(T.self, from: data)
    }

    private func post<Body: Encodable, T: Decodable>(_ path: String, body: Body) async throws -> T {
        var req = try await request(path, method: "POST")
        req.httpBody = try JSONEncoder.realtime.encode(body)
        let (data, response) = try await session.data(for: req)
        try Self.checkStatus(response)
        return try JSONDecoder.realtime.decode(T.self, from: data)
    }

    private func put<Body: Encodable>(_ path: String, body: Body) async throws {
        var req = try await request(path, method: "PUT")
        req.httpBody = try JSONEncoder.realtime.encode(body)
        let (_, response) = try await session.data(for: req)
        try Self.checkStatus(response)
    }

    private static func checkStatus(_ response: URLResponse) throws {
        guard let http = response as? HTTPURLResponse, (200...299).contains(http.statusCode) else { throw ChatPayError.network }
    }
}
