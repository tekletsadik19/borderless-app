import Foundation

// MARK: - Models

/// A single rate alert: fire when `pair` crosses `targetRate`.
public struct RateAlert: Equatable, Identifiable, Sendable {
    public let id: String
    public let sendCurrency: String
    public let receiveCurrency: String
    public let targetRate: Double
    public let currentRate: Double
    public var isActive: Bool
    public let createdAt: Date

    public init(id: String, sendCurrency: String, receiveCurrency: String,
                targetRate: Double, currentRate: Double, isActive: Bool, createdAt: Date) {
        self.id = id
        self.sendCurrency = sendCurrency
        self.receiveCurrency = receiveCurrency
        self.targetRate = targetRate
        self.currentRate = currentRate
        self.isActive = isActive
        self.createdAt = createdAt
    }

    /// The rate has been met or surpassed.
    public var isTriggered: Bool { currentRate >= targetRate }

    /// E.g. "EUR → ETB"
    public var pairLabel: String { "\(sendCurrency) → \(receiveCurrency)" }
}

/// A single data point for a trend sparkline.
public struct RateDataPoint: Equatable, Sendable {
    public let date: Date
    public let rate: Double
    public init(date: Date, rate: Double) { self.date = date; self.rate = rate }
}

public struct RateHistory: Equatable, Sendable {
    public let pair: String
    public let points: [RateDataPoint]
    public let low: Double
    public let high: Double
    public let current: Double

    public init(pair: String, points: [RateDataPoint], low: Double, high: Double, current: Double) {
        self.pair = pair
        self.points = points
        self.low = low
        self.high = high
        self.current = current
    }
}

// MARK: - Protocol

public enum RateAlertError: Error, Equatable, Sendable { case network, notFound, rateTooLow, rateTooHigh }

public protocol RateAlertsClient: Sendable {
    func alerts() async throws -> [RateAlert]
    func create(sendCurrency: String, receiveCurrency: String, targetRate: Double) async throws -> RateAlert
    func update(id: String, targetRate: Double) async throws -> RateAlert
    func delete(id: String) async throws
    func history(sendCurrency: String, receiveCurrency: String, days: Int) async throws -> RateHistory
}

// MARK: - Stub

/// Deterministic stub with a plausible EUR→ETB scenario.
public struct StubRateAlertsClient: RateAlertsClient {
    public var latency: Duration
    public init(latency: Duration = .milliseconds(300)) { self.latency = latency }

    private func wait() async throws { if latency > .zero { try await Task.sleep(for: latency) } }

    /// The current rate in the stub world.
    public static let currentRate = 165.0

    public func alerts() async throws -> [RateAlert] {
        try await wait()
        return [
            RateAlert(id: "alert-1", sendCurrency: "EUR", receiveCurrency: "ETB",
                      targetRate: 170, currentRate: Self.currentRate, isActive: true,
                      createdAt: Date().addingTimeInterval(-3 * 86_400)),
            RateAlert(id: "alert-2", sendCurrency: "EUR", receiveCurrency: "ETB",
                      targetRate: 160, currentRate: Self.currentRate, isActive: false,
                      createdAt: Date().addingTimeInterval(-7 * 86_400)),
        ]
    }

    public func create(sendCurrency: String, receiveCurrency: String, targetRate: Double) async throws -> RateAlert {
        try await wait()
        return RateAlert(id: "alert-\(UUID().uuidString.prefix(6))", sendCurrency: sendCurrency, receiveCurrency: receiveCurrency,
                         targetRate: targetRate, currentRate: Self.currentRate, isActive: true, createdAt: .now)
    }

    public func update(id: String, targetRate: Double) async throws -> RateAlert {
        try await wait()
        return RateAlert(id: id, sendCurrency: "EUR", receiveCurrency: "ETB",
                         targetRate: targetRate, currentRate: Self.currentRate, isActive: true,
                         createdAt: Date().addingTimeInterval(-86_400))
    }

    public func delete(id: String) async throws {
        try await wait()
    }

    public func history(sendCurrency: String, receiveCurrency: String, days: Int) async throws -> RateHistory {
        try await wait()
        let now = Date()
        let points = (0..<days).map { day -> RateDataPoint in
            let date = now.addingTimeInterval(Double(-days + day) * 86_400)
            let jitter = Double.random(in: -2...2)
            return RateDataPoint(date: date, rate: Self.currentRate + jitter)
        }
        return RateHistory(pair: "\(sendCurrency)/\(receiveCurrency)", points: points,
                           low: Self.currentRate - 5, high: Self.currentRate + 5, current: Self.currentRate)
    }
}
