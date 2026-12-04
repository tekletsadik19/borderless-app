import BorderlessAPI
import Connect
import Foundation

/// A started verification: the ID the uploads and submission name, and the
/// access token for the vendor's mobile SDK (Sumsub). The token is not used
/// yet: the app captures photos itself and uploads them through the backend.
public struct KycSession: Equatable, Sendable {
    public let id: String
    public let sdkAccessToken: String
    public let sdkTokenExpiresAt: Date
    /// True when the backend's vendor is the simulator.
    public let simulated: Bool
}

/// Talks to the real `kyc.v1.KycService` (served by the compliance service):
/// the vendor behind it is Sumsub, or its simulator until Sumsub credentials
/// are configured.
///
/// A real vendor reviews asynchronously, so `submit` often reports
/// `.needsReview` (still pending) and the decision arrives later; read it with
/// `currentStatus()`. The simulator decides at once, by last name, exactly
/// like `StubKycClient`.
///
/// Every call carries the signed-in user's bearer token; the service checks it
/// with identity-auth and only ever acts on this user's verification.
public actor RealKycClient: KycClient {
    private nonisolated let client: any Borderless_Kyc_V1_KycServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?
    private var lastSession: KycSession?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Kyc_V1_KycServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Kyc_V1_KycServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw KycError.network }
    }

    /// The session from the most recent `start`, with its SDK token.
    public var session: KycSession? { lastSession }

    // MARK: KycClient

    public func start(document: KycDocumentType, applicant: PersonalDetails) async throws -> String {
        try await startSession(document: document, applicant: applicant).id
    }

    /// Starts (or restarts) verification and returns the full session,
    /// including the vendor SDK token.
    public func startSession(document: KycDocumentType, applicant: PersonalDetails) async throws -> KycSession {
        var details = Borderless_Kyc_V1_Applicant()
        details.firstName = applicant.firstName
        details.lastName = applicant.lastName
        details.birthYear = Int32(clamping: applicant.birthYear)
        details.birthMonth = Int32(clamping: applicant.birthMonth)
        details.birthDay = Int32(clamping: applicant.birthDay)
        details.countryCode = applicant.countryCode
        var request = Borderless_Kyc_V1_StartVerificationRequest()
        request.documentType = Self.proto(document)
        request.applicant = details
        let response = try Self.unwrap(await client.startVerification(request: request, headers: try await headers()))
        let session = KycSession(id: response.verificationID, sdkAccessToken: response.sdkAccessToken,
                                 sdkTokenExpiresAt: Date(timeIntervalSince1970: TimeInterval(response.sdkTokenExpiresAtUnix)),
                                 simulated: response.status.simulated)
        lastSession = session
        return session
    }

    public func upload(sessionID: String, photo: KycPhoto, jpeg: Data) async throws {
        var request = Borderless_Kyc_V1_UploadDocumentRequest()
        request.verificationID = sessionID
        request.photo = photo == .selfie ? .selfie : .documentFront
        request.jpeg = jpeg
        _ = try Self.unwrap(await client.uploadDocument(request: request, headers: try await headers()))
    }

    public func submit(sessionID: String) async throws -> KycOutcome {
        var request = Borderless_Kyc_V1_SubmitVerificationRequest()
        request.verificationID = sessionID
        let response = try Self.unwrap(await client.submitVerification(request: request, headers: try await headers()))
        return Self.outcome(response.status.state)
    }

    public func currentStatus() async throws -> VerificationStatus {
        let response = try Self.unwrap(await client.getVerificationStatus(request: Borderless_Kyc_V1_GetVerificationStatusRequest(), headers: try await headers()))
        return Self.status(response.status.state)
    }

    // MARK: Mapping

    static func proto(_ document: KycDocumentType) -> Borderless_Kyc_V1_DocumentType {
        switch document {
        case .passport: .passport
        case .idCard: .idCard
        case .residencePermit: .residencePermit
        }
    }

    /// What the result screen shows after submitting. A decision still to
    /// come, or one a person must make, both read "we're checking".
    static func outcome(_ state: Borderless_Kyc_V1_VerificationState) -> KycOutcome {
        switch state {
        case .verified: .approved
        case .retryRequired, .rejected: .rejected
        default: .needsReview
        }
    }

    /// The session-level status the app keeps.
    static func status(_ state: Borderless_Kyc_V1_VerificationState) -> VerificationStatus {
        switch state {
        case .verified: .verified
        case .pending, .manualReview: .pending
        default: .notStarted
        }
    }

    /// A session that is unknown, someone else's, or no longer in progress
    /// (and a state that forbids starting) is `.invalidSession`; anything
    /// else, including a provider that cannot be reached, is `.network`.
    static func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        if let message = response.message { return message }
        switch response.error?.code {
        case .notFound, .failedPrecondition, .invalidArgument: throw KycError.invalidSession
        default: throw KycError.network
        }
    }
}
