import BorderlessNetworking
import XCTest
@testable import Borderless

final class OnboardingReducerTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_000)

    private func reduce(_ state: inout OnboardingState, _ actions: OnboardingAction...) -> OnboardingEffect? {
        var last: OnboardingEffect?
        for action in actions { last = OnboardingState.reduce(&state, action) }
        return last
    }

    private func type(_ digits: String, into state: inout OnboardingState) -> OnboardingEffect? {
        var last: OnboardingEffect?
        for digit in digits.compactMap(\.wholeNumberValue) { last = OnboardingState.reduce(&state, .passcodeDigit(digit)) }
        return last
    }

    private func onCodeStep() -> OnboardingState {
        OnboardingState(step: .code, country: Country.all[0], phone: "612345678", otpRequestID: "r1", otpSentAt: nil)
    }

    // MARK: welcome and phone

    func testWelcomeLeadsToPhoneWithTheChosenIntent() {
        var state = OnboardingState()
        XCTAssertEqual(state.step, .welcome)
        XCTAssertFalse(state.showsBack)
        _ = reduce(&state, .getStarted(.logIn))
        XCTAssertEqual(state.step, .phone)
        XCTAssertEqual(state.intent, .logIn)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .welcome)
    }

    func testLanguageCanBeChangedFromTheWelcomeScreen() {
        var state = OnboardingState()
        _ = reduce(&state, .selectLanguage(.tigrinya))
        XCTAssertEqual(state.language, .tigrinya)
    }

    func testPhoneInputKeepsOnlyDigitsAndCapsLength() {
        var state = OnboardingState(step: .phone)
        _ = reduce(&state, .phoneChanged("6 12-34 (56) 78 9012345"))
        XCTAssertEqual(state.phone, "612345678901")
    }

    func testTooShortPhoneIsNotSubmitted() {
        var state = OnboardingState(step: .phone)
        _ = reduce(&state, .phoneChanged("12345"))
        XCTAssertNil(reduce(&state, .submitPhone))
        XCTAssertFalse(state.isLoading)
    }

    func testPhoneIsSentInE164WithoutTheTrunkZero() {
        var state = OnboardingState(step: .phone, country: Country(regionCode: "NL", dialCode: "31", nameKey: "NL"))
        _ = reduce(&state, .phoneChanged("0612345678"))
        XCTAssertEqual(reduce(&state, .submitPhone), .requestOTP(identifier: "+31612345678"))
        XCTAssertTrue(state.isLoading)
    }

    func testCountryChangeChangesTheDialCode() {
        var state = OnboardingState(step: .phone)
        let ethiopia = Country.all.first { $0.regionCode == "ET" }!
        _ = reduce(&state, .selectCountry(ethiopia), .phoneChanged("911223344"))
        XCTAssertEqual(state.e164, "+251911223344")
    }

    func testOTPRequestedAdvancesToCodeAndStartsTheResendTimer() {
        var state = OnboardingState(step: .phone, phone: "612345678", isLoading: true)
        _ = reduce(&state, .otpRequested(.success(OTPChallenge(requestID: "r1", resendAfter: .seconds(45))), at: t0))
        XCTAssertEqual(state.step, .code)
        XCTAssertEqual(state.otpRequestID, "r1")
        XCTAssertFalse(state.isLoading)
        XCTAssertEqual(state.resendRemaining(now: t0.addingTimeInterval(10)), .seconds(35))
        XCTAssertEqual(state.resendRemaining(now: t0.addingTimeInterval(60)), .zero)
    }

    func testOTPRequestFailureStaysOnPhoneWithAnError() {
        var state = OnboardingState(step: .phone, isLoading: true)
        _ = reduce(&state, .otpRequested(.failure(.network), at: t0))
        XCTAssertEqual(state.step, .phone)
        XCTAssertEqual(state.failure, .network)
    }

    // MARK: code

    func testCodeInputIsSanitisedAndCapped() {
        var state = onCodeStep()
        _ = reduce(&state, .codeChanged("12a3-45678"))
        XCTAssertEqual(state.code, "123456")
    }

    func testResendIsRefusedUntilTheCountdownEnds() {
        var state = onCodeStep()
        state.otpSentAt = t0
        XCTAssertNil(reduce(&state, .resendCode(now: t0.addingTimeInterval(5))))
        XCTAssertEqual(reduce(&state, .resendCode(now: t0.addingTimeInterval(46))), .requestOTP(identifier: state.e164))
    }

    func testWrongCodeClearsInputAndShowsFailure() {
        var state = onCodeStep()
        state.code = "000000"
        XCTAssertEqual(reduce(&state, .submitCode), .verifyOTP(requestID: "r1", code: "000000"))
        _ = reduce(&state, .otpVerified(.failure(.invalidCode)))
        XCTAssertEqual(state.failure, .invalidCode)
        XCTAssertEqual(state.code, "")
        XCTAssertEqual(state.step, .code)
    }

    func testNewUserGoesToCreatePasscodeAndReturningUserToEnterPasscode() {
        var newUser = onCodeStep()
        _ = reduce(&newUser, .otpVerified(.success(OTPVerification(preAuthToken: "p", isNewUser: true))))
        XCTAssertEqual(newUser.step, .createPasscode)

        var returning = onCodeStep()
        _ = reduce(&returning, .otpVerified(.success(OTPVerification(preAuthToken: "p", isNewUser: false))))
        XCTAssertEqual(returning.step, .enterPasscode)
    }

    // MARK: passcode

    func testWeakPasscodeIsRejectedLocally() {
        var state = OnboardingState(step: .createPasscode)
        XCTAssertNil(type("123456", into: &state))
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertEqual(state.failure, .weakPasscode)
        XCTAssertEqual(state.passcode, "")
    }

    func testMismatchedConfirmationRestartsWithoutCallingTheServer() {
        var state = OnboardingState(step: .createPasscode, preAuthToken: "t")
        _ = type("482915", into: &state)
        XCTAssertEqual(state.step, .confirmPasscode)
        XCTAssertNil(type("482916", into: &state))
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertEqual(state.failure, .passcodeMismatch)
    }

    func testMatchingConfirmationCreatesTheAccountAndLocksInput() {
        var state = OnboardingState(step: .createPasscode, language: .tigrinya, preAuthToken: "t")
        _ = type("482915", into: &state)
        XCTAssertEqual(type("482915", into: &state), .setPasscode(preAuthToken: "t", passcode: "482915", language: .tigrinya))
        XCTAssertTrue(state.isLoading)
        XCTAssertNil(reduce(&state, .passcodeDigit(1)), "input is locked while the request is in flight")
        _ = reduce(&state, .accountCreated(.success(AuthSession(userID: "u"))))
        XCTAssertEqual(state.step, .personalDetails, "a new account must give personal details before anything else")
    }

    func testServerRejectingTheNewPasscodeSendsUserBackToCreate() {
        var state = OnboardingState(step: .confirmPasscode, passcode: "482915", confirmPasscode: "482915", isLoading: true)
        _ = reduce(&state, .accountCreated(.failure(.weakPIN)))
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertEqual(state.failure, .weakPasscode)
        XCTAssertEqual(state.passcode, "")
    }

    func testReturningUserLogsInWithTheirPasscode() {
        var state = OnboardingState(step: .enterPasscode, preAuthToken: "t", isNewUser: false)
        XCTAssertEqual(type("482915", into: &state), .logIn(preAuthToken: "t", passcode: "482915"))
        _ = reduce(&state, .loggedIn(.success(AuthSession(userID: "u"))))
        XCTAssertEqual(state.step, .biometrics)
    }

    func testWrongPasscodeClearsDotsAndKeepsTheUserOnTheScreen() {
        var state = OnboardingState(step: .enterPasscode, preAuthToken: "t", passcode: "000000", isLoading: true)
        _ = reduce(&state, .loggedIn(.failure(.wrongPIN)))
        XCTAssertEqual(state.step, .enterPasscode)
        XCTAssertEqual(state.failure, .wrongPasscode)
        XCTAssertEqual(state.passcode, "")
        XCTAssertFalse(state.isLoading)
    }

    func testPasscodeDeleteRemovesTheLastDigit() {
        var state = OnboardingState(step: .createPasscode, passcode: "48")
        _ = reduce(&state, .passcodeDelete)
        XCTAssertEqual(state.passcode, "4")
    }

    // MARK: opt-ins and finish

    func testFaceIDOptInThenNotificationsThenFinish() {
        var state = OnboardingState(step: .biometrics, session: AuthSession(userID: "u"))
        XCTAssertEqual(reduce(&state, .enableBiometrics), .requestBiometrics)
        _ = reduce(&state, .biometricsResolved(true))
        XCTAssertEqual(state.step, .notifications)
        XCTAssertTrue(state.biometricsEnabled)
        XCTAssertEqual(reduce(&state, .enableNotifications), .requestNotifications)
        XCTAssertEqual(
            reduce(&state, .notificationsResolved),
            .finish(AuthSession(userID: "u"), state.language, biometricsEnabled: true, verification: .notStarted)
        )
    }

    func testSkippingBothOptInsStillFinishesWithFaceIDOff() {
        var state = OnboardingState(step: .biometrics, session: AuthSession(userID: "u"))
        _ = reduce(&state, .skipBiometrics)
        XCTAssertFalse(state.biometricsEnabled)
        XCTAssertEqual(
            reduce(&state, .skipNotifications),
            .finish(AuthSession(userID: "u"), state.language, biometricsEnabled: false, verification: .notStarted)
        )
    }

    func testCannotFinishWithoutASession() {
        var state = OnboardingState(step: .notifications)
        XCTAssertNil(reduce(&state, .skipNotifications))
    }

    // MARK: back

    func testBackNavigationAndLoadingLock() {
        var state = onCodeStep()
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .phone)
        state.isLoading = true
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .phone, "back is ignored while loading")
    }

    func testThereIsNoBackOutOfTheOptIns() {
        XCTAssertFalse(OnboardingState(step: .biometrics).showsBack)
        XCTAssertFalse(OnboardingState(step: .notifications).showsBack)
    }

    // MARK: Sign in with Apple

    func testAppleSignInLeadsToTheSamePasscodeStepsAsACode() {
        var state = OnboardingState()
        XCTAssertEqual(reduce(&state, .appleAuthorized(identityToken: "tok", nonce: "n")), .verifyApple(identityToken: "tok", nonce: "n"))
        XCTAssertTrue(state.isLoading)
        _ = reduce(&state, .appleVerified(.success(OTPVerification(preAuthToken: "p", isNewUser: true))))
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertEqual(state.preAuthToken, "p")

        var returning = OnboardingState()
        _ = reduce(&returning, .appleAuthorized(identityToken: "tok", nonce: "n"), .appleVerified(.success(OTPVerification(preAuthToken: "p", isNewUser: false))))
        XCTAssertEqual(returning.step, .enterPasscode)
    }

    func testAppleFailureStaysOnWelcomeWithAMessageAndIgnoresDoubleTaps() {
        var state = OnboardingState()
        _ = reduce(&state, .appleAuthorized(identityToken: "tok", nonce: "n"))
        XCTAssertNil(reduce(&state, .appleAuthorized(identityToken: "tok", nonce: "n")), "a second tap while verifying does nothing")
        _ = reduce(&state, .appleVerified(.failure(.invalidCode)))
        XCTAssertEqual(state.step, .welcome)
        XCTAssertEqual(state.failure, .appleFailed)
        XCTAssertFalse(state.isLoading)
        _ = reduce(&state, .appleFailed)
        XCTAssertEqual(state.failure, .appleFailed)
    }

    // MARK: forgot passcode

    func testForgotPasscodeResetsThroughCreateAndConfirm() {
        var state = OnboardingState(step: .enterPasscode, preAuthToken: "t", isNewUser: false)
        _ = reduce(&state, .forgotPasscode)
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertTrue(state.isResetting)
        _ = type("482915", into: &state)
        XCTAssertEqual(type("482915", into: &state), .resetPasscode(preAuthToken: "t", passcode: "482915"))
        _ = reduce(&state, .loggedIn(.success(AuthSession(userID: "u"))))
        XCTAssertEqual(state.step, .biometrics, "a reset goes straight to opt-ins: personal details already exist")
        XCTAssertFalse(state.isResetting)
    }

    func testBackOutOfResetReturnsToEnterPasscode() {
        var state = OnboardingState(step: .enterPasscode, preAuthToken: "t", isNewUser: false)
        _ = reduce(&state, .forgotPasscode, .back)
        XCTAssertEqual(state.step, .enterPasscode)
        XCTAssertFalse(state.isResetting)
    }

    func testFailedResetStaysOnCreateWithAnError() {
        var state = OnboardingState(step: .confirmPasscode, preAuthToken: "t", isResetting: true, isLoading: true)
        _ = reduce(&state, .loggedIn(.failure(.invalidCode)))
        XCTAssertEqual(state.step, .createPasscode)
        XCTAssertEqual(state.failure, .invalidCode)
    }

    func testForgotPasscodeOnlyExistsOnTheEnterPasscodeStep() {
        var state = OnboardingState(step: .createPasscode)
        XCTAssertNil(reduce(&state, .forgotPasscode))
        XCTAssertFalse(state.isResetting)
    }

    // MARK: personal details

    private let today = Date(timeIntervalSince1970: 1_790_000_000) // 2026-09-21

    private func draft(first: String = "Selam", last: String = "Tesfaye", day: String = "14", month: String = "3", year: String = "1990") -> OnboardingState.DetailsDraft {
        OnboardingState.DetailsDraft(firstName: first, lastName: last, day: day, month: month, year: year, country: Country.all[0])
    }

    func testDetailsInputIsSanitised() {
        var state = OnboardingState(step: .personalDetails)
        _ = reduce(&state, .detailsEdited(draft(day: "1a4", month: "0-3", year: "19900")))
        XCTAssertEqual(state.draft.day, "14")
        XCTAssertEqual(state.draft.month, "03")
        XCTAssertEqual(state.draft.year, "1990")
    }

    func testDateFieldFormatsAsYouTypeAndBackspacesCleanly() {
        var draft = OnboardingState.DetailsDraft()
        for (typed, shown) in [("1", "1"), ("14", "14"), ("140", "14/0"), ("14/03", "14/03"), ("14/031", "14/03/1"), ("14/031990", "14/03/1990")] {
            draft.dateText = typed
            XCTAssertEqual(draft.dateText, shown, "typed \(typed)")
        }
        draft.dateText = "14/03/1990"
        XCTAssertEqual([draft.day, draft.month, draft.year], ["14", "03", "1990"])
        draft.dateText = "14/03/199"
        XCTAssertEqual(draft.year, "199", "backspace removes one digit")
        draft.dateText = "14/"
        XCTAssertEqual(draft.dateText, "14", "deleting the slash deletes cleanly and does not trap the cursor")
        draft.dateText = "1a4-03 19909999"
        XCTAssertEqual(draft.dateText, "14/03/1990", "letters and extra digits are ignored")
    }

    func testFormatDateHelper() {
        XCTAssertEqual(OnboardingState.DetailsDraft.formatDate("14031990"), "14/03/1990")
        XCTAssertEqual(OnboardingState.DetailsDraft.formatDate("14/03/1990999"), "14/03/1990")
        XCTAssertEqual(OnboardingState.DetailsDraft.formatDate("14/"), "14")
        XCTAssertEqual(OnboardingState.DetailsDraft.formatDate(""), "")
    }

    func testDetailsMustBeCompleteAndAdultBeforeSaving() {
        var state = OnboardingState(step: .personalDetails)
        _ = reduce(&state, .detailsEdited(draft(first: "")))
        XCTAssertNil(reduce(&state, .submitDetails(now: today)), "a name is required")
        _ = reduce(&state, .detailsEdited(draft(year: "2015")))
        XCTAssertNil(reduce(&state, .submitDetails(now: today)), "under 18 cannot continue")
        XCTAssertEqual(state.draft.dateProblem(now: today), .notAnAdult)
        _ = reduce(&state, .detailsEdited(draft(day: "31", month: "2")))
        XCTAssertEqual(state.draft.dateProblem(now: today), .notADate)
        XCTAssertNil(reduce(&state, .submitDetails(now: today)))
    }

    func testValidDetailsAreSavedThenVerificationIsOffered() {
        var state = OnboardingState(step: .personalDetails)
        _ = reduce(&state, .detailsEdited(draft()))
        guard case .saveDetails(let details)? = reduce(&state, .submitDetails(now: today)) else { return XCTFail("expected saveDetails") }
        XCTAssertEqual(details.lastName, "Tesfaye")
        XCTAssertEqual(details.birthYear, 1990)
        XCTAssertEqual(details.countryCode, Country.all[0].regionCode)
        _ = reduce(&state, .detailsSaved(.success(.done)))
        XCTAssertEqual(state.step, .kycIntro)
    }

    func testFailedSaveKeepsTheUserOnTheFormWithTheirInput() {
        var state = OnboardingState(step: .personalDetails)
        _ = reduce(&state, .detailsEdited(draft()), .submitDetails(now: today), .detailsSaved(.failure(.network)))
        XCTAssertEqual(state.step, .personalDetails)
        XCTAssertEqual(state.failure, .network)
        XCTAssertEqual(state.draft.firstName, "Selam")
    }

    // MARK: identity verification

    private func onKycDocumentStep() -> OnboardingState {
        var state = OnboardingState(step: .kycDocumentType)
        state.draft = draft()
        return state
    }

    func testVerificationCanBeSkippedFromTheIntro() {
        var state = OnboardingState(step: .kycIntro)
        _ = reduce(&state, .skipVerification)
        XCTAssertEqual(state.step, .biometrics)
        XCTAssertEqual(state.verification, .notStarted)
    }

    func testChoosingADocumentStartsAVerificationWithTheApplicantDetails() {
        var state = onKycDocumentStep()
        guard case .startKyc(let type, let applicant)? = reduce(&state, .documentSelected(.passport)) else { return XCTFail("expected startKyc") }
        XCTAssertEqual(type, .passport)
        XCTAssertEqual(applicant.firstName, "Selam")
        _ = reduce(&state, .kycStarted(.success("s1")))
        XCTAssertEqual(state.step, .kycCaptureDocument)
    }

    func testDocumentThenSelfieThenSubmit() {
        var state = onKycDocumentStep()
        _ = reduce(&state, .documentSelected(.idCard), .kycStarted(.success("s1")))
        XCTAssertEqual(reduce(&state, .photoCaptured(Data([1]))), .uploadPhoto(sessionID: "s1", photo: .documentFront, data: Data([1])))
        XCTAssertNil(reduce(&state, .photoCaptured(Data([9]))), "no second capture while uploading")
        _ = reduce(&state, .photoUploaded(.success(.done)))
        XCTAssertEqual(state.step, .kycSelfie)
        XCTAssertEqual(reduce(&state, .photoCaptured(Data([2]))), .uploadPhoto(sessionID: "s1", photo: .selfie, data: Data([2])))
        XCTAssertEqual(reduce(&state, .photoUploaded(.success(.done))), .submitKyc(sessionID: "s1"))
        XCTAssertEqual(state.step, .kycChecking)
    }

    func testOutcomesMapToVerificationStatus() {
        for (outcome, expected) in [(KycOutcome.approved, VerificationStatus.verified), (.needsReview, .pending), (.rejected, .notStarted)] {
            var state = OnboardingState(step: .kycChecking)
            _ = reduce(&state, .kycFinished(.success(outcome)))
            XCTAssertEqual(state.step, .kycResult)
            XCTAssertEqual(state.verification, expected)
        }
    }

    func testRejectedRetryStartsAFreshVerificationButANetworkErrorResubmits() {
        var rejected = onKycDocumentStep()
        rejected.step = .kycResult
        rejected.kycSessionID = "s1"
        rejected.kycOutcome = .rejected
        _ = reduce(&rejected, .retryVerification)
        XCTAssertEqual(rejected.step, .kycDocumentType)
        XCTAssertNil(rejected.kycSessionID)

        var errored = OnboardingState(step: .kycChecking, kycSessionID: "s1")
        _ = reduce(&errored, .kycFinished(.failure(.network)))
        XCTAssertEqual(errored.step, .kycResult)
        XCTAssertEqual(reduce(&errored, .retryVerification), .submitKyc(sessionID: "s1"))
    }

    func testVerificationStatusTravelsWithTheFinishEffect() {
        var state = OnboardingState(step: .kycResult, session: AuthSession(userID: "u"))
        _ = reduce(&state, .kycFinished(.success(.approved)), .continueAfterVerification, .skipBiometrics)
        XCTAssertEqual(
            reduce(&state, .skipNotifications),
            .finish(AuthSession(userID: "u"), state.language, biometricsEnabled: false, verification: .verified)
        )
    }

    func testBackInsideVerification() {
        var state = OnboardingState(step: .kycCaptureDocument)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .kycDocumentType)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .kycIntro)
        XCTAssertFalse(OnboardingState(step: .personalDetails).showsBack, "no way back into a created account's signup")
    }
}
