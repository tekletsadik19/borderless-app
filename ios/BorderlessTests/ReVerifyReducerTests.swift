import BorderlessNetworking
import XCTest
@testable import Borderless

final class ReVerifyReducerTests: XCTestCase {
    private func reduce(_ state: inout ReVerifyState, _ actions: ReVerifyAction...) -> ReVerifyEffect? {
        var last: ReVerifyEffect?
        for action in actions { last = ReVerifyState.reduce(&state, action) }
        return last
    }

    func testHappyPathToApproved() {
        var state = ReVerifyState()
        XCTAssertEqual(reduce(&state, .verifyNow), nil)
        XCTAssertEqual(state.step, .documentType)

        XCTAssertEqual(reduce(&state, .documentSelected(.passport)), .startKyc(.passport))
        XCTAssertTrue(state.isLoading)

        _ = reduce(&state, .kycStarted(.success("session-1")))
        XCTAssertEqual(state.step, .captureDocument)
        XCTAssertFalse(state.isLoading)

        XCTAssertEqual(reduce(&state, .photoCaptured(Data([1]))), .uploadPhoto(sessionID: "session-1", photo: .documentFront, data: Data([1])))
        _ = reduce(&state, .photoUploaded(.success(.done)))
        XCTAssertEqual(state.step, .captureSelfie)

        XCTAssertEqual(reduce(&state, .photoCaptured(Data([2]))), .uploadPhoto(sessionID: "session-1", photo: .selfie, data: Data([2])))
        XCTAssertEqual(reduce(&state, .photoUploaded(.success(.done))), .submitKyc(sessionID: "session-1"))
        XCTAssertEqual(state.step, .checking)

        _ = reduce(&state, .kycFinished(.success(.approved)))
        XCTAssertEqual(state.step, .result)
        XCTAssertEqual(state.outcome, .approved)
    }

    func testNetworkFailureDuringStartShowsFailureAtDocumentType() {
        var state = ReVerifyState(step: .documentType)
        _ = reduce(&state, .documentSelected(.idCard))
        _ = reduce(&state, .kycStarted(.failure(.network)))
        XCTAssertEqual(state.step, .documentType)
        XCTAssertTrue(state.failed)
        XCTAssertFalse(state.isLoading)
    }

    func testRetryAfterRejectionRestartsAtDocumentType() {
        var state = ReVerifyState(step: .result, sessionID: "s1", outcome: .rejected)
        _ = reduce(&state, .retry)
        XCTAssertEqual(state.step, .documentType)
        XCTAssertNil(state.sessionID)
        XCTAssertNil(state.outcome)
    }

    func testRetryAfterANetworkFailureWithNoOutcomeResubmitsTheSameSession() {
        var state = ReVerifyState(step: .result, sessionID: "s1", outcome: nil, failed: true)
        XCTAssertEqual(reduce(&state, .retry), .submitKyc(sessionID: "s1"))
        XCTAssertEqual(state.step, .checking)
        XCTAssertFalse(state.failed)
    }

    func testActionsAreIgnoredOutsideTheirStep() {
        var state = ReVerifyState()
        XCTAssertNil(reduce(&state, .documentSelected(.passport)))
        XCTAssertEqual(state.step, .intro)
        XCTAssertNil(reduce(&state, .retry))
    }
}
