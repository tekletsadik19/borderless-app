import Foundation

// MARK: - Wire format

/// One event over the socket: a discriminated envelope, the standard shape
/// for a WebSocket protocol (a `type` tag plus a typed payload), so the
/// gateway can add event kinds later without breaking older clients.
public struct RealtimeEnvelope: Codable, Sendable {
    public let type: String
    public let threadID: String?
    public let message: ChatPayMessage?
    /// The client's own heartbeat/ack; the gateway echoes it back so RTT is
    /// observable without a separate metrics channel.
    public let nonce: String?

    public init(type: String, threadID: String? = nil, message: ChatPayMessage? = nil, nonce: String? = nil) {
        self.type = type
        self.threadID = threadID
        self.message = message
        self.nonce = nonce
    }

    public static func messageCreated(threadID: String, message: ChatPayMessage) -> RealtimeEnvelope {
        RealtimeEnvelope(type: "message.created", threadID: threadID, message: message)
    }

    public static let ping = RealtimeEnvelope(type: "ping", nonce: UUID().uuidString)
}

/// What the app does with an incoming envelope; kept separate from the wire
/// type so a future event kind that the client doesn't understand yet just
/// gets dropped in `decode(_:)` rather than crashing the parse.
public enum RealtimeEvent: Equatable, Sendable {
    case messageCreated(threadID: String, message: ChatPayMessage)
    case pong
}

// MARK: - Transport

/// A live socket, or a fake one in tests. `URLSessionWebSocketTask` conforms
/// via the extension below; nothing here is iOS-specific.
public protocol WebSocketConnecting: Sendable {
    func send(_ data: Data) async throws
    /// Suspends until the next message; throws when the socket closes.
    /// (Named distinctly from `URLSessionWebSocketTask.receive()`, whose
    /// different return type Swift can't use alone to disambiguate a call.)
    func receiveData() async throws -> Data
    func close()
}

extension URLSessionWebSocketTask: WebSocketConnecting {
    public func send(_ data: Data) async throws {
        try await send(.data(data))
    }

    public func receiveData() async throws -> Data {
        switch try await receive() {
        case .data(let data): return data
        case .string(let text): return Data(text.utf8)
        @unknown default: return Data()
        }
    }

    public func close() { cancel(with: .goingAway, reason: nil) }
}

/// Opens a `WebSocketConnecting`. The real one is a thin wrapper over
/// `URLSession`; tests inject one that hands back a scripted fake.
public protocol WebSocketConnectionFactory: Sendable {
    func open(url: URL, token: String?) -> any WebSocketConnecting
}

public struct URLSessionWebSocketFactory: WebSocketConnectionFactory {
    public init() {}

    public func open(url: URL, token: String?) -> any WebSocketConnecting {
        var request = URLRequest(url: url)
        // The handshake carries auth, same as any other authenticated
        // request; nothing per-message needs signing after that.
        if let token { request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        return URLSession.shared.webSocketTask(with: request)
    }
}

/// The `realtime-gateway` connection itself: connect, reconnect with
/// backoff, heartbeat, and a stream of decoded events. `ChatPayClient`
/// conformance (reads/writes) is a separate, thin layer on top of this —
/// this type only owns the socket's lifecycle.
public actor RealtimeGatewayTransport {
    public enum ConnectionState: Equatable, Sendable { case disconnected, connecting, connected }

    private let url: URL
    private let tokenProvider: @Sendable () async -> String?
    private let factory: any WebSocketConnectionFactory
    private var connection: (any WebSocketConnecting)?
    private var receiveTask: Task<Void, Never>?
    private var heartbeatTask: Task<Void, Never>?
    private var reconnectAttempt = 0
    private var continuation: AsyncStream<RealtimeEvent>.Continuation?
    public private(set) var state: ConnectionState = .disconnected

    /// Standard exponential backoff with a cap and jitter, so a gateway
    /// restart doesn't get thundered by every client reconnecting in lockstep.
    static let baseDelay: Duration = .seconds(1)
    static let maxDelay: Duration = .seconds(30)
    /// Most load balancers/proxies drop an idle connection around 60s;
    /// pinging well under that keeps the socket alive without much chatter.
    static let heartbeatInterval: Duration = .seconds(25)

    public init(url: URL, tokenProvider: @escaping @Sendable () async -> String? = { nil }, factory: any WebSocketConnectionFactory = URLSessionWebSocketFactory()) {
        self.url = url
        self.tokenProvider = tokenProvider
        self.factory = factory
    }

    /// Events from the moment this is called; connects on first access.
    public func events() -> AsyncStream<RealtimeEvent> {
        AsyncStream { continuation in
            self.continuation = continuation
            Task { await self.connect() }
        }
    }

    public func send(_ envelope: RealtimeEnvelope) async {
        guard let connection, let data = try? JSONEncoder.realtime.encode(envelope) else { return }
        try? await connection.send(data)
    }

    private func connect() async {
        guard state != .connected else { return }
        state = .connecting
        let token = await tokenProvider()
        let socket = factory.open(url: url, token: token)
        connection = socket
        state = .connected
        reconnectAttempt = 0
        startHeartbeat()
        receiveTask = Task { await self.receiveLoop(socket) }
    }

    private func receiveLoop(_ socket: any WebSocketConnecting) async {
        while !Task.isCancelled {
            do {
                let data = try await socket.receiveData()
                guard let envelope = try? JSONDecoder.realtime.decode(RealtimeEnvelope.self, from: data) else { continue }
                if let event = Self.decode(envelope) { continuation?.yield(event) }
            } catch {
                await handleDisconnect()
                return
            }
        }
    }

    private static func decode(_ envelope: RealtimeEnvelope) -> RealtimeEvent? {
        switch envelope.type {
        case "message.created":
            guard let threadID = envelope.threadID, let message = envelope.message else { return nil }
            return .messageCreated(threadID: threadID, message: message)
        case "pong": return .pong
        default: return nil // Forward-compatible: an event kind this build doesn't know yet is just dropped.
        }
    }

    private func startHeartbeat() {
        heartbeatTask?.cancel()
        heartbeatTask = Task {
            while !Task.isCancelled {
                try? await Task.sleep(for: Self.heartbeatInterval)
                guard !Task.isCancelled else { return }
                await send(.ping)
            }
        }
    }

    private func handleDisconnect() async {
        state = .disconnected
        heartbeatTask?.cancel()
        connection = nil
        reconnectAttempt += 1
        let exponent = min(reconnectAttempt, 6) // caps growth before hitting maxDelay anyway
        let scaled = min(Self.baseDelay.components.seconds << exponent, Self.maxDelay.components.seconds)
        let jitter = Double.random(in: 0.8...1.2)
        try? await Task.sleep(for: .seconds(Double(scaled) * jitter))
        guard !Task.isCancelled else { return }
        await connect()
    }

    public func disconnect() {
        receiveTask?.cancel()
        heartbeatTask?.cancel()
        connection?.close()
        connection = nil
        state = .disconnected
        continuation?.finish()
    }
}

extension JSONEncoder {
    /// Epoch milliseconds as an integer: exact on the wire, unlike a
    /// fractional-seconds double, which can lose a bit on decode and break
    /// strict equality — and a common convention for a real API to use.
    public static let realtime: JSONEncoder = {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .custom { date, encoder in
            var container = encoder.singleValueContainer()
            try container.encode(Int64((date.timeIntervalSince1970 * 1000).rounded()))
        }
        return encoder
    }()
}

extension JSONDecoder {
    public static let realtime: JSONDecoder = {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let millis = try container.decode(Int64.self)
            return Date(timeIntervalSince1970: Double(millis) / 1000)
        }
        return decoder
    }()
}
