import BorderlessNetworking
import Foundation

/// Everything the onboarding screens render, changed only by
/// `OnboardingState.reduce`, a pure function, so every transition
/// (including the illegal ones) is unit-tested without a UI.
///
/// Flow:  welcome -> phone -> code -> ( new user: create -> confirm
///                                    | returning: enter passcode )
///        -> (new user: personal details -> identity verification, skippable)
///        -> Face ID opt-in -> notifications opt-in -> app
///
/// Sign in with Apple replaces phone + code; "Forgot passcode?" replaces
/// enter-passcode with create/confirm against ResetPin.
struct OnboardingState: Equatable {
    enum Step: Equatable {
        case welcome, phone, code, createPasscode, confirmPasscode, enterPasscode
        case personalDetails, kycIntro, kycDocumentType, kycCaptureDocument, kycSelfie, kycChecking, kycResult
        case biometrics, notifications
    }

    enum Intent: Equatable { case signUp, logIn }

    enum Failure: Equatable {
        case invalidCode, weakPasscode, passcodeMismatch, wrongPasscode, tooManyAttempts, deviceAlreadyRegistered, network, appleFailed
    }

    /// The personal-details form as typed. Kept as text so a half-entered
    /// date is representable; `details` is non-nil only when it is complete.
    struct DetailsDraft: Equatable {
        var firstName = ""
        var lastName = ""
        var day = ""
        var month = ""
        var year = ""
        var country: Country = .deviceDefault

        /// The date as one string, "14/03/1990", slashes added as digits
        /// arrive. One field means no focus hopping to drop keystrokes.
        var dateText: String {
            get { Self.formatDate(day + month + year) }
            set {
                let digits = newValue.filter { $0.isASCII && $0.isNumber }.prefix(8)
                day = String(digits.prefix(2))
                month = String(digits.dropFirst(2).prefix(2))
                year = String(digits.dropFirst(4).prefix(4))
            }
        }

        /// Keeps at most 8 digits and inserts the slashes: "14031990" -> "14/03/1990".
        static func formatDate(_ raw: String) -> String {
            var out = ""
            for (index, character) in raw.filter({ $0.isASCII && $0.isNumber }).prefix(8).enumerated() {
                if index == 2 || index == 4 { out.append("/") }
                out.append(character)
            }
            return out
        }

        /// Digits only, capped: 2 for day and month, 4 for the year.
        func sanitized() -> DetailsDraft {
            var copy = self
            copy.firstName = String(firstName.prefix(60))
            copy.lastName = String(lastName.prefix(60))
            copy.day = String(day.filter { $0.isASCII && $0.isNumber }.prefix(2))
            copy.month = String(month.filter { $0.isASCII && $0.isNumber }.prefix(2))
            copy.year = String(year.filter { $0.isASCII && $0.isNumber }.prefix(4))
            return copy
        }

        var details: PersonalDetails? {
            guard let d = Int(day), let m = Int(month), year.count == 4, let y = Int(year) else { return nil }
            let value = PersonalDetails(
                firstName: firstName.trimmingCharacters(in: .whitespaces), lastName: lastName.trimmingCharacters(in: .whitespaces),
                birthDay: d, birthMonth: m, birthYear: y, countryCode: country.regionCode
            )
            return value.hasNames ? value : nil
        }

        func isComplete(now: Date) -> Bool { details?.isAdult(on: now) == true }

        /// A fully typed date that cannot be right, worth telling the user about.
        func dateProblem(now: Date) -> DateProblem? {
            guard day.count >= 1, month.count >= 1, year.count == 4, let y = Int(year), let m = Int(month), let d = Int(day) else { return nil }
            let probe = PersonalDetails(firstName: "x", lastName: "x", birthDay: d, birthMonth: m, birthYear: y, countryCode: "NL")
            guard probe.birthDate() != nil else { return .notADate }
            return probe.isAdult(on: now) ? nil : .notAnAdult
        }
    }

    enum DateProblem: Equatable { case notADate, notAnAdult }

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
    var isResetting = false
    var draft = DetailsDraft()
    var kycDocument: KycDocumentType?
    var kycSessionID: String?
    var kycOutcome: KycOutcome?
    var verification: VerificationStatus = .notStarted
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
        case .welcome, .biometrics, .notifications, .personalDetails, .kycIntro, .kycChecking, .kycResult: false
        default: true
        }
    }

    func resendRemaining(now: Date) -> Duration {
        guard let sent = otpSentAt else { return .zero }
        let elapsed = Duration.seconds(now.timeIntervalSince(sent))
        return max(.zero, resendAfter - elapsed)
    }
}

/// A successful call with nothing to return (`Void` is not Equatable).
enum Ack: Equatable, Sendable { case done }

enum OnboardingAction: Equatable {
    case getStarted(OnboardingState.Intent)
    case appleAuthorized(identityToken: String, nonce: String)
    case appleFailed
    case appleVerified(Result<OTPVerification, IdentityError>)
    case forgotPasscode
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
    case detailsEdited(OnboardingState.DetailsDraft)
    case submitDetails(now: Date)
    case detailsSaved(Result<Ack, ProfileError>)
    case verifyNow
    case skipVerification
    case documentSelected(KycDocumentType)
    case kycStarted(Result<String, KycError>)
    case photoCaptured(Data)
    case photoUploaded(Result<Ack, KycError>)
    case kycFinished(Result<KycOutcome, KycError>)
    case retryVerification
    case continueAfterVerification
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
    case verifyApple(identityToken: String, nonce: String)
    case resetPasscode(preAuthToken: String, passcode: String)
    case saveDetails(PersonalDetails)
    case startKyc(KycDocumentType, applicant: PersonalDetails)
    case uploadPhoto(sessionID: String, photo: KycPhoto, data: Data)
    case submitKyc(sessionID: String)
    case requestBiometrics
    case requestNotifications
    case finish(AuthSession, AppLanguage, biometricsEnabled: Bool, verification: VerificationStatus)
}

extension OnboardingState {
    static func reduce(_ state: inout OnboardingState, _ action: OnboardingAction) -> OnboardingEffect? {
        switch action {
        case .getStarted(let intent):
            state.intent = intent
            state.step = .phone

        case .appleAuthorized(let token, let nonce):
            guard state.step == .welcome, !state.isLoading else { return nil }
            state.isLoading = true
            state.failure = nil
            return .verifyApple(identityToken: token, nonce: nonce)

        case .appleFailed:
            state.isLoading = false
            state.failure = .appleFailed

        case .appleVerified(.success(let verification)):
            state.isLoading = false
            return enterPasscodeFlow(&state, verification)

        case .appleVerified(.failure):
            state.isLoading = false
            state.failure = .appleFailed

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
            return enterPasscodeFlow(&state, verification)

        case .otpVerified(.failure(let error)):
            state.isLoading = false
            state.code = ""
            state.failure = Failure(error)

        case .forgotPasscode:
            guard state.step == .enterPasscode, !state.isLoading else { return nil }
            state.isResetting = true
            state.passcode = ""
            state.confirmPasscode = ""
            state.failure = nil
            state.step = .createPasscode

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

        case .accountCreated(.success(let session)):
            state.isLoading = false
            state.session = session
            state.step = .personalDetails

        case .loggedIn(.success(let session)):
            state.isLoading = false
            state.session = session
            state.isResetting = false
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
            state.confirmPasscode = ""
            if state.isResetting { state.step = .createPasscode }
            state.failure = Failure(error)

        case .detailsEdited(let draft):
            guard state.step == .personalDetails else { return nil }
            state.draft = draft.sanitized()
            state.failure = nil

        case .submitDetails(let now):
            guard state.step == .personalDetails, !state.isLoading, state.draft.isComplete(now: now), let details = state.draft.details else { return nil }
            state.isLoading = true
            state.failure = nil
            return .saveDetails(details)

        case .detailsSaved(.success):
            state.isLoading = false
            state.step = .kycIntro

        case .detailsSaved(.failure):
            state.isLoading = false
            state.failure = .network

        case .verifyNow:
            guard state.step == .kycIntro else { return nil }
            state.step = .kycDocumentType

        case .skipVerification:
            guard state.step == .kycIntro || state.step == .kycResult else { return nil }
            state.step = .biometrics

        case .documentSelected(let type):
            guard state.step == .kycDocumentType, !state.isLoading, let applicant = state.draft.details else { return nil }
            state.kycDocument = type
            state.isLoading = true
            state.failure = nil
            return .startKyc(type, applicant: applicant)

        case .kycStarted(.success(let id)):
            state.isLoading = false
            state.kycSessionID = id
            state.step = .kycCaptureDocument

        case .kycStarted(.failure):
            state.isLoading = false
            state.failure = .network

        case .photoCaptured(let data):
            guard let id = state.kycSessionID, !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .kycCaptureDocument:
                state.isLoading = true
                return .uploadPhoto(sessionID: id, photo: .documentFront, data: data)
            case .kycSelfie:
                state.isLoading = true
                return .uploadPhoto(sessionID: id, photo: .selfie, data: data)
            default:
                return nil
            }

        case .photoUploaded(.success):
            state.isLoading = false
            switch state.step {
            case .kycCaptureDocument:
                state.step = .kycSelfie
            case .kycSelfie:
                guard let id = state.kycSessionID else { return nil }
                state.step = .kycChecking
                return .submitKyc(sessionID: id)
            default:
                break
            }

        case .photoUploaded(.failure):
            state.isLoading = false
            state.failure = .network

        case .kycFinished(.success(let outcome)):
            state.kycOutcome = outcome
            state.verification = switch outcome {
            case .approved: .verified
            case .needsReview: .pending
            case .rejected: .notStarted
            }
            state.step = .kycResult

        case .kycFinished(.failure):
            state.kycOutcome = nil
            state.failure = .network
            state.step = .kycResult

        case .retryVerification:
            guard state.step == .kycResult else { return nil }
            state.failure = nil
            if state.kycOutcome == nil, let id = state.kycSessionID {
                state.step = .kycChecking
                return .submitKyc(sessionID: id)
            }
            state.kycSessionID = nil
            state.kycOutcome = nil
            state.step = .kycDocumentType

        case .continueAfterVerification:
            guard state.step == .kycResult else { return nil }
            state.step = .biometrics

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
            return .finish(session, state.language, biometricsEnabled: state.biometricsEnabled, verification: state.verification)

        case .back:
            guard !state.isLoading else { return nil }
            state.failure = nil
            switch state.step {
            case .phone: state.step = .welcome
            case .code: state.step = .phone
            case .createPasscode:
                if state.isResetting {
                    state.isResetting = false
                    state.passcode = ""
                    state.step = .enterPasscode
                } else {
                    state.step = .code
                }
            case .enterPasscode: state.step = .code
            case .confirmPasscode:
                state.confirmPasscode = ""
                state.step = .createPasscode
            case .kycDocumentType: state.step = .kycIntro
            case .kycCaptureDocument, .kycSelfie: state.step = .kycDocumentType
            default: return nil
            }
        }
        return nil
    }

    /// Both verification methods (code, Apple) converge here.
    private static func enterPasscodeFlow(_ state: inout OnboardingState, _ verification: OTPVerification) -> OnboardingEffect? {
        state.preAuthToken = verification.preAuthToken
        state.isNewUser = verification.isNewUser
        state.isResetting = false
        state.passcode = ""
        state.confirmPasscode = ""
        state.step = verification.isNewUser ? .createPasscode : .enterPasscode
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
            if state.isResetting { return .resetPasscode(preAuthToken: token, passcode: state.passcode) }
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
        case .deviceAlreadyRegistered: self = .deviceAlreadyRegistered
        case .network: self = .network
        }
    }
}
