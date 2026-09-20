import BorderlessNetworking

/// Everything the onboarding screens render, and nothing else. Changed
/// only by `OnboardingState.reduce`, which is a pure function, so every
/// transition, including the illegal ones, is unit-tested without a UI.
struct OnboardingState: Equatable {
    enum Step: Equatable { case welcome, language, identifier, otp, createPIN, confirmPIN, done }

    enum Failure: Equatable {
        case invalidCode, weakPIN, pinMismatch, tooManyAttempts, network
    }

    var step: Step = .welcome
    var language: AppLanguage?
    var identifier = ""
    var otpRequestID: String?
    var code = ""
    var preAuthToken: String?
    var pin = ""
    var confirmPIN = ""
    var isLoading = false
    var failure: Failure?

    static let codeLength = 6

    /// 1-based position in the progress bar; nil where none is shown.
    static let progressSteps = 5
    var progress: Int? {
        switch step {
        case .welcome, .done: nil
        case .language: 1
        case .identifier: 2
        case .otp: 3
        case .createPIN: 4
        case .confirmPIN: 5
        }
    }

    var canContinueFromLanguage: Bool { language != nil }
    var canSubmitIdentifier: Bool { Self.isPlausibleIdentifier(identifier) && !isLoading }
    var canSubmitCode: Bool { code.count == Self.codeLength && !isLoading }

    /// A loose shape check (an "@", or 8+ digits). The server is the
    /// judge; this only stops obviously empty input.
    static func isPlausibleIdentifier(_ raw: String) -> Bool {
        let value = raw.trimmingCharacters(in: .whitespaces)
        if value.contains("@") { return value.count >= 5 }
        return value.filter(\.isNumber).count >= 8
    }
}

enum OnboardingAction: Equatable {
    case getStarted
    case selectLanguage(AppLanguage)
    case continueFromLanguage
    case identifierChanged(String)
    case submitIdentifier
    case otpRequested(Result<OTPChallenge, IdentityError>)
    case codeChanged(String)
    case submitCode
    case otpVerified(Result<OTPVerification, IdentityError>)
    case pinDigit(Int)
    case pinDelete
    case pinSet(Result<AuthSession, IdentityError>)
    case back
}

/// Work the reducer asks the view model to perform. The result comes
/// back as another action.
enum OnboardingEffect: Equatable {
    case requestOTP(identifier: String)
    case verifyOTP(requestID: String, code: String)
    case setPIN(preAuthToken: String, pin: String, language: AppLanguage)
}

extension OnboardingState {
    static func reduce(_ state: inout OnboardingState, _ action: OnboardingAction) -> OnboardingEffect? {
        switch action {
        case .getStarted:
            state.step = .language

        case .selectLanguage(let language):
            state.language = language

        case .continueFromLanguage:
            guard state.canContinueFromLanguage else { return nil }
            state.step = .identifier

        case .identifierChanged(let value):
            state.identifier = value
            state.failure = nil

        case .submitIdentifier:
            guard state.canSubmitIdentifier else { return nil }
            state.isLoading = true
            state.failure = nil
            return .requestOTP(identifier: state.identifier.trimmingCharacters(in: .whitespaces))

        case .otpRequested(.success(let challenge)):
            state.isLoading = false
            state.otpRequestID = challenge.requestID
            state.code = ""
            state.step = .otp

        case .otpRequested(.failure(let error)):
            state.isLoading = false
            state.failure = Failure(error)

        case .codeChanged(let value):
            state.code = String(value.filter(\.isASCII).filter(\.isNumber).prefix(Self.codeLength))
            state.failure = nil

        case .submitCode:
            guard state.canSubmitCode, let requestID = state.otpRequestID else { return nil }
            state.isLoading = true
            state.failure = nil
            return .verifyOTP(requestID: requestID, code: state.code)

        case .otpVerified(.success(let verification)):
            state.isLoading = false
            state.preAuthToken = verification.preAuthToken
            state.pin = ""
            state.confirmPIN = ""
            state.step = .createPIN

        case .otpVerified(.failure(let error)):
            state.isLoading = false
            state.code = ""
            state.failure = Failure(error)

        case .pinDigit(let digit):
            guard !state.isLoading, (0...9).contains(digit) else { return nil }
            state.failure = nil
            switch state.step {
            case .createPIN:
                guard state.pin.count < PinPolicy.length else { return nil }
                state.pin.append(String(digit))
                if state.pin.count == PinPolicy.length {
                    if PinPolicy.isAcceptable(state.pin) {
                        state.step = .confirmPIN
                    } else {
                        state.pin = ""
                        state.failure = .weakPIN
                    }
                }
            case .confirmPIN:
                guard state.confirmPIN.count < PinPolicy.length else { return nil }
                state.confirmPIN.append(String(digit))
                if state.confirmPIN.count == PinPolicy.length {
                    guard state.confirmPIN == state.pin else {
                        state.pin = ""
                        state.confirmPIN = ""
                        state.step = .createPIN
                        state.failure = .pinMismatch
                        return nil
                    }
                    guard let token = state.preAuthToken, let language = state.language else { return nil }
                    state.isLoading = true
                    return .setPIN(preAuthToken: token, pin: state.pin, language: language)
                }
            default:
                return nil
            }

        case .pinDelete:
            guard !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .createPIN: _ = state.pin.popLast()
            case .confirmPIN: _ = state.confirmPIN.popLast()
            default: return nil
            }

        case .pinSet(.success):
            state.isLoading = false
            state.step = .done

        case .pinSet(.failure(let error)):
            state.isLoading = false
            state.pin = ""
            state.confirmPIN = ""
            state.step = .createPIN
            state.failure = Failure(error)

        case .back:
            guard !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .language: state.step = .welcome
            case .identifier: state.step = .language
            case .otp: state.step = .identifier
            case .confirmPIN:
                state.confirmPIN = ""
                state.step = .createPIN
            default: return nil
            }
        }
        return nil
    }
}

private extension OnboardingState.Failure {
    init(_ error: IdentityError) {
        switch error {
        case .invalidCode: self = .invalidCode
        case .weakPIN: self = .weakPIN
        case .tooManyAttempts: self = .tooManyAttempts
        case .network: self = .network
        }
    }
}
