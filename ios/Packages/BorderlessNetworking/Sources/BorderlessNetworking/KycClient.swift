import Foundation

public enum KycDocumentType: String, CaseIterable, Sendable, Identifiable {
    case passport, idCard, residencePermit
    public var id: String { rawValue }
}

public enum KycPhoto: Equatable, Sendable { case documentFront, selfie }

public enum KycOutcome: Equatable, Sendable {
    /// Identity confirmed: full limits.
    case approved
    /// A person at the vendor needs to look (usually within a day).
    case needsReview
    /// Could not verify; the user may try again.
    case rejected
}

public enum KycError: Error, Equatable, Sendable {
    case network
    case invalidSession
}

/// The identity-verification vendor boundary, seen from the app. Mirrors
/// the backend's `kyc.v1.KycService` (Sumsub behind it, or its simulator):
/// start a check, upload the photos, submit, get a decision, and read the
/// decision later when the vendor took its time.
public protocol KycClient: Sendable {
    func start(document: KycDocumentType, applicant: PersonalDetails) async throws -> String
    func upload(sessionID: String, photo: KycPhoto, jpeg: Data) async throws
    func submit(sessionID: String) async throws -> KycOutcome
    /// Where the signed-in user stands now.
    func currentStatus() async throws -> VerificationStatus
}

/// Simulated vendor. Needs both photos before it will decide; a last name
/// of "Review" or "Reject" forces those outcomes, mirroring the backend
/// simulator's named scenarios.
public actor StubKycClient: KycClient {
    private struct Check { var photos: Set<String> = []; var lastName = "" }

    private let latency: Duration
    private var checks: [String: Check] = [:]
    private var status: VerificationStatus = .notStarted

    public init(latency: Duration = .milliseconds(500)) { self.latency = latency }

    public func start(document: KycDocumentType, applicant: PersonalDetails) async throws -> String {
        try await Task.sleep(for: latency)
        let id = UUID().uuidString
        checks[id] = Check(lastName: applicant.lastName)
        return id
    }

    public func upload(sessionID: String, photo: KycPhoto, jpeg: Data) async throws {
        try await Task.sleep(for: latency)
        guard var check = checks[sessionID] else { throw KycError.invalidSession }
        check.photos.insert(photo == .selfie ? "selfie" : "front")
        checks[sessionID] = check
    }

    public func submit(sessionID: String) async throws -> KycOutcome {
        try await Task.sleep(for: latency * 3)
        guard let check = checks[sessionID], check.photos.count == 2 else { throw KycError.invalidSession }
        let outcome: KycOutcome
        switch check.lastName.lowercased() {
        case "review": outcome = .needsReview
        case "reject": outcome = .rejected
        default: outcome = .approved
        }
        status = switch outcome {
        case .approved: .verified
        case .needsReview: .pending
        case .rejected: .notStarted
        }
        return outcome
    }

    public func currentStatus() async throws -> VerificationStatus { status }
}

/// Where a sender stands with identity verification, kept with the session
/// so the app can nudge anyone who skipped it.
public enum VerificationStatus: String, Codable, Sendable {
    case notStarted, pending, verified
}
