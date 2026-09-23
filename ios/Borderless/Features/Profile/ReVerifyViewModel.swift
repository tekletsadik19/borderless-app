import BorderlessNetworking
import Foundation
import Observation

@MainActor
@Observable
final class ReVerifyViewModel: Identifiable {
    let id = UUID()
    private(set) var state = ReVerifyState()
    private let kyc: any KycClient
    private let applicant: PersonalDetails
    /// Called once with the outcome's verification status, whenever the
    /// sheet should close: after a decision, or "Not now".
    let onFinished: (VerificationStatus) -> Void

    init(kyc: any KycClient, applicant: PersonalDetails, onFinished: @escaping (VerificationStatus) -> Void) {
        self.kyc = kyc
        self.applicant = applicant
        self.onFinished = onFinished
    }

    /// What the session's verification status should become if the sheet
    /// closes right now: the decision if there is one, else unchanged.
    var resultingStatus: VerificationStatus {
        switch state.outcome {
        case .approved: .verified
        case .needsReview: .pending
        case .rejected, nil: .notStarted
        }
    }

    func send(_ action: ReVerifyAction) {
        guard let effect = ReVerifyState.reduce(&state, action) else { return }
        Task { await run(effect) }
    }

    private func run(_ effect: ReVerifyEffect) async {
        switch effect {
        case .startKyc(let document):
            send(.kycStarted(await attempt(KycError.network) { try await self.kyc.start(document: document, applicant: self.applicant) }))
        case .uploadPhoto(let sessionID, let photo, let data):
            send(.photoUploaded(await attempt(KycError.network) { try await self.kyc.upload(sessionID: sessionID, photo: photo, jpeg: data); return Ack.done }))
        case .submitKyc(let sessionID):
            send(.kycFinished(await attempt(KycError.network) { try await self.kyc.submit(sessionID: sessionID) }))
        }
    }

    private func attempt<T: Sendable, E: Error & Sendable>(_ fallback: E, _ work: @Sendable () async throws -> T) async -> Result<T, E> {
        do { return .success(try await work()) } catch let error as E { return .failure(error) } catch { return .failure(fallback) }
    }
}
