import BorderlessNetworking
import XCTest
@testable import Borderless

// MARK: Fakes

/// A scripted socket: feeds queued messages to `receiveData()`, and can be
/// told to fail (simulating a dropped connection) to exercise reconnect.
/// A plain class with a lock, not an actor: the protocol's `close()` is
/// synchronous, which an actor can't satisfy directly.
final class FakeConnection: WebSocketConnecting, @unchecked Sendable {
    private let lock = NSLock()
    private var inbox: [Data] = []
    private var waiters: [CheckedContinuation<Data, Error>] = []
    private var closed = false
    private var _sent: [Data] = []
    var sent: [Data] { lock.withLock { _sent } }

    func push(_ envelope: RealtimeEnvelope) {
        let data = try! JSONEncoder.realtime.encode(envelope)
        lock.lock()
        if let waiter = waiters.first {
            waiters.removeFirst()
            lock.unlock()
            waiter.resume(returning: data)
        } else {
            inbox.append(data)
            lock.unlock()
        }
    }

    func fail() {
        lock.lock()
        closed = true
        let pending = waiters
        waiters.removeAll()
        lock.unlock()
        for waiter in pending { waiter.resume(throwing: URLError(.networkConnectionLost)) }
    }

    func send(_ data: Data) async throws { lock.withLock { _sent.append(data) } }

    func receiveData() async throws -> Data {
        lock.lock()
        if closed { lock.unlock(); throw URLError(.networkConnectionLost) }
        if !inbox.isEmpty { let next = inbox.removeFirst(); lock.unlock(); return next }
        return try await withCheckedThrowingContinuation { continuation in
            waiters.append(continuation)
            lock.unlock()
        }
    }

    func close() { lock.withLock { closed = true } }
}

private extension NSLock {
    func withLock<T>(_ body: () -> T) -> T {
        lock(); defer { unlock() }
        return body()
    }
}

final class FakeConnectionFactory: WebSocketConnectionFactory, @unchecked Sendable {
    private(set) var opened: [(url: URL, token: String?)] = []
    /// Handed out in order; each `open` pops the next scripted connection.
    var connections: [FakeConnection] = []

    func open(url: URL, token: String?) -> any WebSocketConnecting {
        opened.append((url, token))
        return connections.isEmpty ? FakeConnection() : connections.removeFirst()
    }
}

// MARK: Wire format

final class RealtimeEnvelopeCodingTests: XCTestCase {
    func testEveryMessageKindRoundTripsThroughJSON() throws {
        // The wire format is millisecond-precise (a common API convention);
        // an in-memory `.now` carries finer precision than that, so pin a
        // millisecond-aligned date here rather than asserting the wire can
        // round-trip more precision than it actually carries.
        let sentAt = Date(timeIntervalSince1970: 1_700_000_000.123)
        let messages: [ChatPayMessage] = [
            .text(ChatPayText(body: "Hi", sentAt: sentAt, isMine: true, senderName: "Mom")),
            .transferCard(ChatPayTransferCard(transferID: "t1", sentAt: sentAt, isMine: true)),
            .moneyRequest(ChatPayMoneyRequest(requesterName: "Mom", amount: .eur(4_500), purpose: .education, sentAt: sentAt, isMine: false, status: .declined(reason: "Not now"))),
            .billPhoto(ChatPayBillPhoto(filename: "IMG_1.jpg", sentAt: sentAt, isMine: true, status: .paid(reference: "BL-1234"))),
            .voiceNote(ChatPayVoiceNote(fileURL: URL(fileURLWithPath: "/tmp/a.m4a"), duration: 3.5, sentAt: sentAt, isMine: false, senderName: "Dawit")),
        ]
        for message in messages {
            let envelope = RealtimeEnvelope.messageCreated(threadID: "thread-1", message: message)
            let data = try JSONEncoder.realtime.encode(envelope)
            let decoded = try JSONDecoder.realtime.decode(RealtimeEnvelope.self, from: data)
            XCTAssertEqual(decoded.message, message)
            XCTAssertEqual(decoded.threadID, "thread-1")
        }
    }
}

// MARK: Transport

final class RealtimeGatewayTransportTests: XCTestCase {
    func testDecodesAPushedMessageIntoAnEvent() async throws {
        let factory = FakeConnectionFactory()
        let connection = FakeConnection()
        factory.connections = [connection]
        let transport = RealtimeGatewayTransport(url: URL(string: "wss://example.com")!, factory: factory)

        var iterator = await transport.events().makeAsyncIterator()
        connection.push(.messageCreated(threadID: "thread-1", message: .text(ChatPayText(body: "Selam", isMine: false))))
        let event = await iterator.next()
        guard case .messageCreated(let threadID, let message) = event else { return XCTFail("expected a message") }
        XCTAssertEqual(threadID, "thread-1")
        guard case .text(let text) = message else { return XCTFail() }
        XCTAssertEqual(text.body, "Selam")
    }

    func testAnUnknownEventKindIsDroppedNotCrashed() async throws {
        let factory = FakeConnectionFactory()
        let connection = FakeConnection()
        factory.connections = [connection]
        let transport = RealtimeGatewayTransport(url: URL(string: "wss://example.com")!, factory: factory)

        var iterator = await transport.events().makeAsyncIterator()
        connection.push(RealtimeEnvelope(type: "presence.updated"))
        connection.push(.messageCreated(threadID: "t", message: .text(ChatPayText(body: "hi", isMine: false))))
        let event = await iterator.next()
        XCTAssertNotNil(event) // the known event still arrives; the unknown one was silently skipped
    }

    func testReconnectsWithANewConnectionAfterADrop() async throws {
        let factory = FakeConnectionFactory()
        let first = FakeConnection()
        let second = FakeConnection()
        factory.connections = [first, second]
        let transport = RealtimeGatewayTransport(url: URL(string: "wss://example.com")!, factory: factory)

        var iterator = await transport.events().makeAsyncIterator()
        first.fail()
        // Backoff starts at ~1s; give it enough room without making the test slow.
        second.push(.messageCreated(threadID: "t", message: .text(ChatPayText(body: "back", isMine: false))))
        let event = try await withThrowingTaskGroup(of: RealtimeEvent?.self) { group in
            group.addTask { await iterator.next() }
            group.addTask { try await Task.sleep(for: .seconds(3)); return nil }
            let result = try await group.next()!
            group.cancelAll()
            return result
        }
        XCTAssertNotNil(event, "should reconnect and receive on the second connection")
        XCTAssertEqual(factory.opened.count, 2)
    }

    func testSendEncodesThroughTheActiveConnection() async throws {
        let factory = FakeConnectionFactory()
        let connection = FakeConnection()
        factory.connections = [connection]
        let transport = RealtimeGatewayTransport(url: URL(string: "wss://example.com")!, factory: factory)
        _ = await transport.events()
        // Let the connect() Task scheduled by events() actually run.
        try await Task.sleep(for: .milliseconds(50))
        await transport.send(.messageCreated(threadID: "t1", message: .text(ChatPayText(body: "hi", isMine: true))))
        let sent = connection.sent
        XCTAssertEqual(sent.count, 1)
        let decoded = try JSONDecoder.realtime.decode(RealtimeEnvelope.self, from: sent[0])
        XCTAssertEqual(decoded.threadID, "t1")
    }
}
