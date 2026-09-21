import Foundation

/// Where the money came from. A standard question for larger transfers; the
/// answer goes to the compliance team, never back into the UI as a verdict.
public enum SourceOfFunds: String, CaseIterable, Sendable, Identifiable {
    case salary, savings, business, gift, propertySale, other
    public var id: String { rawValue }
}

/// What we can ask a sender for while a transfer is checked.
public enum ReviewRequest: Equatable, Sendable {
    case sourceOfFunds
}

/// What the sender sees while a transfer is held. Deliberately says nothing
/// about why: describing the reason for a compliance hold can amount to
/// "tipping off" under EU and UK anti-money-laundering law. The sender is
/// told what is needed, roughly how long it takes, and that their money is safe.
public struct TransferReview: Equatable, Sendable {
    public enum Stage: Equatable, Sendable {
        /// An automatic check, usually over in minutes.
        case checking
        /// Waiting for the sender to provide something.
        case needsInformation(ReviewRequest)
        /// The sender answered and a person is looking.
        case reviewing
    }

    public let stage: Stage
    /// The latest we expect an answer. Shown as "usually sooner".
    public let expectedBy: Date
    public let updatedAt: Date

    public init(stage: Stage, expectedBy: Date, updatedAt: Date) {
        self.stage = stage
        self.expectedBy = expectedBy
        self.updatedAt = updatedAt
    }

    public var needsSender: Bool {
        if case .needsInformation = stage { true } else { false }
    }
}

public struct ReviewResponse: Equatable, Sendable {
    public static let maximumNoteLength = 300

    public let request: ReviewRequest
    public let sourceOfFunds: SourceOfFunds
    public let note: String

    public init(request: ReviewRequest = .sourceOfFunds, sourceOfFunds: SourceOfFunds, note: String = "") {
        self.request = request
        self.sourceOfFunds = sourceOfFunds
        self.note = String(note.trimmingCharacters(in: .whitespacesAndNewlines).prefix(Self.maximumNoteLength))
    }
}
