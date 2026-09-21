import Foundation

public enum ProblemCategory: String, CaseIterable, Sendable, Identifiable {
    case moneyNotReceived, wrongAmount, unauthorised, appBug, other
    public var id: String { rawValue }
}

/// A problem report. `hasAttachment` is only a flag: the demo build never
/// collects or uploads images.
public struct ProblemReport: Equatable, Sendable {
    public let category: ProblemCategory
    public let transferID: String?
    public let description: String
    public let hasAttachment: Bool

    public init(category: ProblemCategory, transferID: String?, description: String, hasAttachment: Bool) {
        self.category = category
        self.transferID = transferID
        self.description = description
        self.hasAttachment = hasAttachment
    }
}

public enum SupportError: Error, Equatable, Sendable { case network }

public protocol SupportClient: Sendable {
    /// Idempotent: the same key always returns the same reference, so a
    /// retry after a dropped connection never opens a second case.
    func submit(_ report: ProblemReport, idempotencyKey: String) async throws -> String
}

/// Simulated support desk. The reference is derived from the key, so it is
/// deterministic. `failures` makes the first N calls throw, for retry tests.
public actor StubSupportClient: SupportClient {
    private var remainingFailures: Int
    public private(set) var submissions: [String: ProblemReport] = [:]

    public init(failures: Int = 0) { remainingFailures = failures }

    public func submit(_ report: ProblemReport, idempotencyKey: String) async throws -> String {
        if remainingFailures > 0 { remainingFailures -= 1; throw SupportError.network }
        submissions[idempotencyKey] = report
        return Self.reference(for: idempotencyKey)
    }

    public static func reference(for key: String) -> String {
        var hash: UInt64 = 0xcbf29ce484222325
        for byte in key.utf8 { hash = (hash ^ UInt64(byte)) &* 0x100000001b3 }
        let digits = String(hash % 900_000 + 100_000)
        return "BL-\(digits)"
    }
}
