import BorderlessNetworking
import Foundation

/// The KYC subset of onboarding's flow, standalone: re-entering identity
/// verification from Settings or the Home banner (#21) shouldn't drag
/// someone back through biometrics/notifications opt-in, so this doesn't
/// reuse `OnboardingState` — it's the same shape, scoped to just the check.
struct ReVerifyState: Equatable {
    enum Step: Equatable { case intro, documentType, captureDocument, captureSelfie, checking, result }

    var step: Step = .intro
    var document: KycDocumentType?
    var sessionID: String?
    var outcome: KycOutcome?
    var isLoading = false
    var failed = false
}

enum ReVerifyAction: Equatable {
    case verifyNow
    case documentSelected(KycDocumentType)
    case kycStarted(Result<String, KycError>)
    case photoCaptured(Data)
    case photoUploaded(Result<Ack, KycError>)
    case kycFinished(Result<KycOutcome, KycError>)
    case retry
    case cancel
}

enum ReVerifyEffect: Equatable {
    case startKyc(KycDocumentType)
    case uploadPhoto(sessionID: String, photo: KycPhoto, data: Data)
    case submitKyc(sessionID: String)
}

extension ReVerifyState {
    static func reduce(_ state: inout ReVerifyState, _ action: ReVerifyAction) -> ReVerifyEffect? {
        switch action {
        case .verifyNow:
            guard state.step == .intro else { return nil }
            state.step = .documentType
            state.failed = false

        case .documentSelected(let document):
            guard state.step == .documentType, !state.isLoading else { return nil }
            state.document = document
            state.isLoading = true
            return .startKyc(document)

        case .kycStarted(.success(let sessionID)):
            state.isLoading = false
            state.sessionID = sessionID
            state.step = .captureDocument

        case .kycStarted(.failure):
            state.isLoading = false
            state.failed = true

        case .photoCaptured(let data):
            guard let sessionID = state.sessionID, !state.isLoading else { return nil }
            state.isLoading = true
            switch state.step {
            case .captureDocument: return .uploadPhoto(sessionID: sessionID, photo: .documentFront, data: data)
            case .captureSelfie: return .uploadPhoto(sessionID: sessionID, photo: .selfie, data: data)
            default: return nil
            }

        case .photoUploaded(.success):
            state.isLoading = false
            switch state.step {
            case .captureDocument:
                state.step = .captureSelfie
            case .captureSelfie:
                guard let sessionID = state.sessionID else { return nil }
                state.step = .checking
                return .submitKyc(sessionID: sessionID)
            default:
                break
            }

        case .photoUploaded(.failure):
            state.isLoading = false
            state.failed = true

        case .kycFinished(.success(let outcome)):
            state.outcome = outcome
            state.step = .result

        case .kycFinished(.failure):
            state.outcome = nil
            state.failed = true
            state.step = .result

        case .retry:
            guard state.step == .result else { return nil }
            state.failed = false
            if state.outcome == nil, let sessionID = state.sessionID {
                state.step = .checking
                return .submitKyc(sessionID: sessionID)
            }
            state.sessionID = nil
            state.outcome = nil
            state.step = .documentType

        case .cancel:
            break
        }
        return nil
    }
}
