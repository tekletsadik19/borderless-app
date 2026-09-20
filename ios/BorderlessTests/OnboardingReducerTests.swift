import BorderlessNetworking
import XCTest
@testable import Borderless

final class OnboardingReducerTests: XCTestCase {
    private func reduce(_ state: inout OnboardingState, _ actions: OnboardingAction...) -> OnboardingEffect? {
        var last: OnboardingEffect?
        for action in actions { last = OnboardingState.reduce(&state, action) }
        return last
    }

    private func typePIN(_ pin: String, into state: inout OnboardingState) -> OnboardingEffect? {
        var last: OnboardingEffect?
        for digit in pin.compactMap(\.wholeNumberValue) { last = OnboardingState.reduce(&state, .pinDigit(digit)) }
        return last
    }

    func testWelcomeLeadsToLanguageAndBack() {
        var state = OnboardingState()
        XCTAssertEqual(state.step, .welcome)
        XCTAssertNil(state.progress)
        _ = reduce(&state, .getStarted)
        XCTAssertEqual(state.step, .language)
        XCTAssertEqual(state.progress, 1)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .welcome)
    }

    func testCannotLeaveLanguageStepWithoutChoosing() {
        var state = OnboardingState(step: .language)
        XCTAssertNil(reduce(&state, .continueFromLanguage))
        XCTAssertEqual(state.step, .language)
        _ = reduce(&state, .selectLanguage(.amharic), .continueFromLanguage)
        XCTAssertEqual(state.step, .identifier)
    }

    func testImplausibleIdentifierIsNotSubmitted() {
        var state = OnboardingState(step: .identifier)
        _ = reduce(&state, .identifierChanged("12"))
        XCTAssertNil(reduce(&state, .submitIdentifier))
        XCTAssertFalse(state.isLoading)
    }

    func testIdentifierSubmitRequestsOTPAndAdvancesOnSuccess() {
        var state = OnboardingState(step: .identifier)
        _ = reduce(&state, .identifierChanged(" +31612345678 "))
        XCTAssertEqual(reduce(&state, .submitIdentifier), .requestOTP(identifier: "+31612345678"))
        XCTAssertTrue(state.isLoading)
        _ = reduce(&state, .otpRequested(.success(OTPChallenge(requestID: "r1", resendAfter: .seconds(60)))))
        XCTAssertEqual(state.step, .otp)
        XCTAssertEqual(state.otpRequestID, "r1")
        XCTAssertFalse(state.isLoading)
    }

    func testCodeInputIsSanitisedAndCapped() {
        var state = OnboardingState(step: .otp)
        _ = reduce(&state, .codeChanged("12a3-45678"))
        XCTAssertEqual(state.code, "123456")
    }

    func testWrongCodeClearsInputAndShowsFailure() {
        var state = OnboardingState(step: .otp, otpRequestID: "r1", code: "000000")
        XCTAssertEqual(reduce(&state, .submitCode), .verifyOTP(requestID: "r1", code: "000000"))
        _ = reduce(&state, .otpVerified(.failure(.invalidCode)))
        XCTAssertEqual(state.failure, .invalidCode)
        XCTAssertEqual(state.code, "")
        XCTAssertEqual(state.step, .otp)
    }

    func testWeakPINIsRejectedLocallyWithoutLeavingCreateStep() {
        var state = OnboardingState(step: .createPIN)
        XCTAssertNil(typePIN("123456", into: &state))
        XCTAssertEqual(state.step, .createPIN)
        XCTAssertEqual(state.failure, .weakPIN)
        XCTAssertEqual(state.pin, "")
    }

    func testMismatchedConfirmationRestartsWithoutCallingServer() {
        var state = OnboardingState(step: .createPIN, language: .english, preAuthToken: "t")
        _ = typePIN("482915", into: &state)
        XCTAssertEqual(state.step, .confirmPIN)
        XCTAssertNil(typePIN("482916", into: &state))
        XCTAssertEqual(state.step, .createPIN)
        XCTAssertEqual(state.failure, .pinMismatch)
        XCTAssertEqual(state.pin, "")
    }

    func testMatchingConfirmationSetsPINAndFinishes() {
        var state = OnboardingState(step: .createPIN, language: .tigrinya, preAuthToken: "t")
        _ = typePIN("482915", into: &state)
        XCTAssertEqual(typePIN("482915", into: &state), .setPIN(preAuthToken: "t", pin: "482915", language: .tigrinya))
        XCTAssertTrue(state.isLoading)
        XCTAssertNil(reduce(&state, .pinDigit(1)), "input is locked while the request is in flight")
        _ = reduce(&state, .pinSet(.success(AuthSession(userID: "u"))))
        XCTAssertEqual(state.step, .done)
    }

    func testServerRejectingPINSendsUserBackToCreate() {
        var state = OnboardingState(step: .confirmPIN, pin: "482915", confirmPIN: "482915", isLoading: true)
        _ = reduce(&state, .pinSet(.failure(.weakPIN)))
        XCTAssertEqual(state.step, .createPIN)
        XCTAssertEqual(state.failure, .weakPIN)
        XCTAssertEqual(state.pin, "")
    }

    func testBackNavigationAndLoadingLock() {
        var state = OnboardingState(step: .otp)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .identifier)
        state.isLoading = true
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .identifier, "back is ignored while loading")
    }

    func testPINDeleteRemovesLastDigit() {
        var state = OnboardingState(step: .createPIN, pin: "48")
        _ = reduce(&state, .pinDelete)
        XCTAssertEqual(state.pin, "4")
    }
}
