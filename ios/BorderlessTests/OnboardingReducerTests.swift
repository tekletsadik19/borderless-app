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
        XCTAssertEqual(state.step, .biometrics)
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
            .finish(AuthSession(userID: "u"), state.language, biometricsEnabled: true)
        )
    }

    func testSkippingBothOptInsStillFinishesWithFaceIDOff() {
        var state = OnboardingState(step: .biometrics, session: AuthSession(userID: "u"))
        _ = reduce(&state, .skipBiometrics)
        XCTAssertFalse(state.biometricsEnabled)
        XCTAssertEqual(
            reduce(&state, .skipNotifications),
            .finish(AuthSession(userID: "u"), state.language, biometricsEnabled: false)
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
}
