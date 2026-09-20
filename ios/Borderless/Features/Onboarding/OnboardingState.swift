import BorderlessNetworking
import Foundation

/// Everything the onboarding screens render, changed only by
/// `OnboardingState.reduce`, a pure function, so every transition
/// (including the illegal ones) is unit-tested without a UI.
///
/// Flow:  welcome -> phone -> code -> ( new user: create -> confirm
///                                    | returning: enter passcode )
///        -> Face ID opt-in -> notifications opt-in -> app
struct OnboardingState: Equatable {
    enum Step: Equatable {
        case welcome, phone, code, createPasscode, confirmPasscode, enterPasscode, biometrics, notifications
    }

    enum Intent: Equatable { case signUp, logIn }

    enum Failure: Equatable {
        case invalidCode, weakPasscode, passcodeMismatch, wrongPasscode, tooManyAttempts, network
    }

    static let codeLength = 6
    static let phoneDigitRange = 6...12

    var step: Step = .welcome
    var intent: Intent = .signUp
    var language: AppLanguage = .deviceDefault
    var country: Country = .deviceDefault
    var phone = ""
    var otpRequestID: String?
    var otpSentAt: Date?
    var resendAfter: Duration = .seconds(45)
    var code = ""
    var preAuthToken: String?
    var isNewUser = true
    var passcode = ""
    var confirmPasscode = ""
    var session: AuthSession?
    var biometricsEnabled = false
    var isLoading = false
    var failure: Failure?

    /// E.164, dropping the national trunk "0" people habitually type.
    var e164: String { "+\(country.dialCode)\(phone.drop { $0 == "0" })" }
    /// "+31 612 345 678": grouped for reading, never for sending.
    var displayPhone: String {
        let digits = Array(phone.drop { $0 == "0" })
        let groups = stride(from: 0, to: digits.count, by: 3).map { String(digits[$0..<min($0 + 3, digits.count)]) }
        return (["+\(country.dialCode)"] + groups).joined(separator: " ")
    }
    var canSubmitPhone: Bool { Self.phoneDigitRange.contains(phone.count) && !isLoading }
    var canSubmitCode: Bool { code.count == Self.codeLength && !isLoading }

    var showsBack: Bool {
        switch step {
        case .welcome, .biometrics, .notifications: false
        default: true
        }
    }

    func resendRemaining(now: Date) -> Duration {
        guard let sent = otpSentAt else { return .zero }
        let elapsed = Duration.seconds(now.timeIntervalSince(sent))
        return max(.zero, resendAfter - elapsed)
    }
}

enum OnboardingAction: Equatable {
    case getStarted(OnboardingState.Intent)
    case selectLanguage(AppLanguage)
    case selectCountry(Country)
    case phoneChanged(String)
    case submitPhone
    case otpRequested(Result<OTPChallenge, IdentityError>, at: Date)
    case resendCode(now: Date)
    case codeChanged(String)
    case submitCode
    case otpVerified(Result<OTPVerification, IdentityError>)
    case passcodeDigit(Int)
    case passcodeDelete
    case accountCreated(Result<AuthSession, IdentityError>)
    case loggedIn(Result<AuthSession, IdentityError>)
    case enableBiometrics
    case skipBiometrics
    case biometricsResolved(Bool)
    case enableNotifications
    case skipNotifications
    case notificationsResolved
    case back
}

/// Work the reducer asks the view model to perform; the outcome returns
/// as another action.
enum OnboardingEffect: Equatable {
    case requestOTP(identifier: String)
    case verifyOTP(requestID: String, code: String)
    case setPasscode(preAuthToken: String, passcode: String, language: AppLanguage)
    case logIn(preAuthToken: String, passcode: String)
    case requestBiometrics
    case requestNotifications
    case finish(AuthSession, AppLanguage, biometricsEnabled: Bool)
}

extension OnboardingState {
    static func reduce(_ state: inout OnboardingState, _ action: OnboardingAction) -> OnboardingEffect? {
        switch action {
        case .getStarted(let intent):
            state.intent = intent
            state.step = .phone

        case .selectLanguage(let language):
            state.language = language

        case .selectCountry(let country):
            state.country = country

        case .phoneChanged(let value):
            state.phone = String(value.filter { $0.isASCII && $0.isNumber }.prefix(phoneDigitRange.upperBound))
            state.failure = nil

        case .submitPhone:
            guard state.canSubmitPhone else { return nil }
            state.isLoading = true
            state.failure = nil
            return .requestOTP(identifier: state.e164)

        case .otpRequested(.success(let challenge), let date):
            state.isLoading = false
            state.otpRequestID = challenge.requestID
            state.otpSentAt = date
            state.resendAfter = challenge.resendAfter
            state.code = ""
            state.step = .code

        case .otpRequested(.failure(let error), _):
            state.isLoading = false
            state.failure = Failure(error)

        case .resendCode(let now):
            guard state.step == .code, !state.isLoading, state.resendRemaining(now: now) == .zero else { return nil }
            state.isLoading = true
            state.failure = nil
            return .requestOTP(identifier: state.e164)

        case .codeChanged(let value):
            state.code = String(value.filter { $0.isASCII && $0.isNumber }.prefix(codeLength))
            state.failure = nil

        case .submitCode:
            guard state.canSubmitCode, let requestID = state.otpRequestID else { return nil }
            state.isLoading = true
            state.failure = nil
            return .verifyOTP(requestID: requestID, code: state.code)

        case .otpVerified(.success(let verification)):
            state.isLoading = false
            state.preAuthToken = verification.preAuthToken
            state.isNewUser = verification.isNewUser
            state.passcode = ""
            state.confirmPasscode = ""
            state.step = verification.isNewUser ? .createPasscode : .enterPasscode

        case .otpVerified(.failure(let error)):
            state.isLoading = false
            state.code = ""
            state.failure = Failure(error)

        case .passcodeDigit(let digit):
            return reduceDigit(&state, digit)

        case .passcodeDelete:
            guard !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .createPasscode, .enterPasscode: _ = state.passcode.popLast()
            case .confirmPasscode: _ = state.confirmPasscode.popLast()
            default: return nil
            }

        case .accountCreated(.success(let session)), .loggedIn(.success(let session)):
            state.isLoading = false
            state.session = session
            state.step = .biometrics

        case .accountCreated(.failure(let error)):
            state.isLoading = false
            state.passcode = ""
            state.confirmPasscode = ""
            state.step = .createPasscode
            state.failure = Failure(error)

        case .loggedIn(.failure(let error)):
            state.isLoading = false
            state.passcode = ""
            state.failure = Failure(error)

        case .enableBiometrics:
            guard state.step == .biometrics, !state.isLoading else { return nil }
            state.isLoading = true
            return .requestBiometrics

        case .skipBiometrics:
            guard state.step == .biometrics else { return nil }
            state.biometricsEnabled = false
            state.step = .notifications

        case .biometricsResolved(let enabled):
            state.isLoading = false
            state.biometricsEnabled = enabled
            state.step = .notifications

        case .enableNotifications:
            guard state.step == .notifications, !state.isLoading else { return nil }
            state.isLoading = true
            return .requestNotifications

        case .skipNotifications, .notificationsResolved:
            guard state.step == .notifications, let session = state.session else { return nil }
            state.isLoading = false
            return .finish(session, state.language, biometricsEnabled: state.biometricsEnabled)

        case .back:
            guard !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .phone: state.step = .welcome
            case .code: state.step = .phone
            case .createPasscode, .enterPasscode: state.step = .code
            case .confirmPasscode:
                state.confirmPasscode = ""
                state.step = .createPasscode
            default: return nil
            }
        }
        return nil
    }

    private static func reduceDigit(_ state: inout OnboardingState, _ digit: Int) -> OnboardingEffect? {
        guard !state.isLoading, (0...9).contains(digit) else { return nil }
        state.failure = nil
        switch state.step {
        case .createPasscode:
            guard state.passcode.count < PinPolicy.length else { return nil }
            state.passcode.append(String(digit))
            guard state.passcode.count == PinPolicy.length else { return nil }
            if PinPolicy.isAcceptable(state.passcode) {
                state.step = .confirmPasscode
            } else {
                state.passcode = ""
                state.failure = .weakPasscode
            }

        case .confirmPasscode:
            guard state.confirmPasscode.count < PinPolicy.length else { return nil }
            state.confirmPasscode.append(String(digit))
            guard state.confirmPasscode.count == PinPolicy.length else { return nil }
            guard state.confirmPasscode == state.passcode else {
                state.passcode = ""
                state.confirmPasscode = ""
                state.step = .createPasscode
                state.failure = .passcodeMismatch
                return nil
            }
            guard let token = state.preAuthToken else { return nil }
            state.isLoading = true
            return .setPasscode(preAuthToken: token, passcode: state.passcode, language: state.language)

        case .enterPasscode:
            guard state.passcode.count < PinPolicy.length else { return nil }
            state.passcode.append(String(digit))
            guard state.passcode.count == PinPolicy.length, let token = state.preAuthToken else { return nil }
            state.isLoading = true
            return .logIn(preAuthToken: token, passcode: state.passcode)

        default:
            return nil
        }
        return nil
    }
}

private extension OnboardingState.Failure {
    init(_ error: IdentityError) {
        switch error {
        case .invalidCode: self = .invalidCode
        case .wrongPIN: self = .wrongPasscode
        case .weakPIN: self = .weakPasscode
        case .tooManyAttempts: self = .tooManyAttempts
        case .network: self = .network
        }
    }
}
