import BorderlessNetworking
import XCTest
@testable import Borderless

final class ChangePasscodeReducerTests: XCTestCase {
    private func type(_ s: inout ChangePasscodeState, _ digits: String) -> ChangePasscodeEffect? {
        var effect: ChangePasscodeEffect?
        for d in digits { effect = ChangePasscode.reduce(&s, .digit(d)) ?? effect }
        return effect
    }

    func testHappyPathSubmitsBothPasscodesThenSucceeds() {
        var s = ChangePasscodeState()
        _ = type(&s, "135790")
        XCTAssertEqual(s.step, .createNew)
        _ = type(&s, "482913")
        XCTAssertEqual(s.step, .confirmNew)
        let effect = type(&s, "482913")
        XCTAssertEqual(effect, .submit(current: "135790", new: "482913"))
        XCTAssertTrue(s.isLoading)
        _ = ChangePasscode.reduce(&s, .finished(.success(())))
        XCTAssertEqual(s, ChangePasscodeState(step: .success))
    }

    func testWeakNewPasscodeIsRejectedWithoutLeavingStep() {
        var s = ChangePasscodeState(step: .createNew, current: "135790")
        _ = type(&s, "123456")
        XCTAssertEqual(s.step, .createNew)
        XCTAssertEqual(s.failure, .weakNew)
        XCTAssertEqual(s.new, "")
    }

    func testNewMustDifferFromCurrent() {
        var s = ChangePasscodeState(step: .createNew, current: "135790")
        _ = type(&s, "135790")
        XCTAssertEqual(s.failure, .sameAsCurrent)
        XCTAssertEqual(s.step, .createNew)
    }

    func testConfirmMismatchRestartsNewPasscode() {
        var s = ChangePasscodeState(step: .confirmNew, current: "135790", new: "482913")
        let effect = type(&s, "482914")
        XCTAssertNil(effect)
        XCTAssertEqual(s.step, .createNew)
        XCTAssertEqual(s.failure, .mismatch)
        XCTAssertEqual(s.current, "135790")
    }

    func testWrongCurrentReturnsToEntryWithAttemptsLeft() {
        var s = ChangePasscodeState(step: .confirmNew, current: "111222", new: "482913", confirm: "482913", isLoading: true)
        _ = ChangePasscode.reduce(&s, .finished(.failure(.wrongCurrent(attemptsLeft: 3))))
        XCTAssertEqual(s.step, .enterCurrent)
        XCTAssertEqual(s.failure, .wrongCurrent(attemptsLeft: 3))
        XCTAssertEqual(s.current, "")
        XCTAssertFalse(s.isLoading)
    }

    func testLockoutBlocksInput() {
        var s = ChangePasscodeState(isLoading: true)
        _ = ChangePasscode.reduce(&s, .finished(.failure(.lockedOut(retryAfter: .seconds(900)))))
        XCTAssertTrue(s.isLockedOut)
        _ = type(&s, "1")
        XCTAssertEqual(s.current, "")
    }

    func testCurrentIsRequiredBeforeNewCanBeEntered() {
        var s = ChangePasscodeState()
        _ = type(&s, "13579")
        XCTAssertEqual(s.step, .enterCurrent)
        XCTAssertEqual(s.new, "")
    }

    func testDeleteAndNonDigitsAndInputAfterSuccess() {
        var s = ChangePasscodeState()
        _ = type(&s, "12a")
        XCTAssertEqual(s.current, "12")
        _ = ChangePasscode.reduce(&s, .delete)
        XCTAssertEqual(s.current, "1")
        var done = ChangePasscodeState(step: .success)
        _ = type(&done, "1")
        XCTAssertEqual(done, ChangePasscodeState(step: .success))
    }
}

final class StubChangePasscodeTests: XCTestCase {
    private let demo = StubIdentityClient.demoPasscode

    func testChangesPasscodeAndOldOneStopsWorking() async throws {
        let stub = StubIdentityClient(latency: .zero)
        try await stub.changePasscode(current: demo, new: "482913")
        try await stub.changePasscode(current: "482913", new: "864209")
        do { try await stub.changePasscode(current: "482913", new: "975310"); XCTFail() } catch {
            XCTAssertEqual(error as? ChangePasscodeError, .wrongCurrent(attemptsLeft: 4))
        }
    }

    func testWrongCurrentThenLockoutWithRetryAfter() async {
        let stub = StubIdentityClient(latency: .zero)
        for left in [4, 3, 2, 1] {
            do { try await stub.changePasscode(current: "000111", new: "482913"); XCTFail() } catch {
                XCTAssertEqual(error as? ChangePasscodeError, .wrongCurrent(attemptsLeft: left))
            }
        }
        do { try await stub.changePasscode(current: "000111", new: "482913"); XCTFail() } catch {
            XCTAssertEqual(error as? ChangePasscodeError, .lockedOut(retryAfter: StubIdentityClient.lockoutDuration))
        }
        // Even the right passcode is refused while locked out.
        do { try await stub.changePasscode(current: demo, new: "482913"); XCTFail() } catch {
            XCTAssertEqual(error as? ChangePasscodeError, .lockedOut(retryAfter: StubIdentityClient.lockoutDuration))
        }
    }

    func testServerEnforcesPolicyAndDifference() async {
        let stub = StubIdentityClient(latency: .zero)
        do { try await stub.changePasscode(current: demo, new: "123456"); XCTFail() } catch {
            XCTAssertEqual(error as? ChangePasscodeError, .weakNew)
        }
        do { try await stub.changePasscode(current: demo, new: demo); XCTFail() } catch {
            XCTAssertEqual(error as? ChangePasscodeError, .sameAsCurrent)
        }
    }
}
