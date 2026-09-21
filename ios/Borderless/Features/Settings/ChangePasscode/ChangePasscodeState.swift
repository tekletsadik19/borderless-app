import BorderlessNetworking
import Foundation

/// Change-passcode flow: enter current -> create new -> confirm new -> done.
/// Pure reducer; the digits live only in memory and are dropped on finish.
struct ChangePasscodeState: Equatable {
    enum Step: Equatable { case enterCurrent, createNew, confirmNew, success }

    enum Failure: Equatable {
        case wrongCurrent(attemptsLeft: Int)
        case lockedOut(retryAfter: Duration)
        case weakNew
        case sameAsCurrent
        case mismatch
        case network
    }

    var step: Step = .enterCurrent
    var current = ""
    var new = ""
    var confirm = ""
    var isLoading = false
    var failure: Failure?

    /// Digits typed on the active step.
    var typedCount: Int {
        switch step {
        case .enterCurrent: current.count
        case .createNew: new.count
        case .confirmNew: confirm.count
        case .success: 0
        }
    }

    var isLockedOut: Bool { if case .lockedOut = failure { true } else { false } }
}

enum ChangePasscodeAction {
    case digit(Character)
    case delete
    /// Server answered the change request.
    case finished(Result<Void, ChangePasscodeError>)
}

enum ChangePasscodeEffect: Equatable {
    case submit(current: String, new: String)
}

enum ChangePasscode {
    static func reduce(_ state: inout ChangePasscodeState, _ action: ChangePasscodeAction) -> ChangePasscodeEffect? {
        switch action {
        case .digit(let digit):
            guard !state.isLoading, !state.isLockedOut, state.step != .success, digit.isASCII, digit.isNumber else { return nil }
            state.failure = nil
            switch state.step {
            case .enterCurrent:
                guard state.current.count < PinPolicy.length else { return nil }
                state.current.append(digit)
                if state.current.count == PinPolicy.length { state.step = .createNew }
            case .createNew:
                guard state.new.count < PinPolicy.length else { return nil }
                state.new.append(digit)
                guard state.new.count == PinPolicy.length else { return nil }
                if !PinPolicy.isAcceptable(state.new) {
                    state.new = ""
                    state.failure = .weakNew
                } else if state.new == state.current {
                    state.new = ""
                    state.failure = .sameAsCurrent
                } else {
                    state.step = .confirmNew
                }
            case .confirmNew:
                guard state.confirm.count < PinPolicy.length else { return nil }
                state.confirm.append(digit)
                guard state.confirm.count == PinPolicy.length else { return nil }
                guard state.confirm == state.new else {
                    state.confirm = ""
                    state.new = ""
                    state.step = .createNew
                    state.failure = .mismatch
                    return nil
                }
                state.isLoading = true
                return .submit(current: state.current, new: state.new)
            case .success: break
            }
            return nil

        case .delete:
            guard !state.isLoading, !state.isLockedOut else { return nil }
            state.failure = nil
            switch state.step {
            case .enterCurrent: state.current = String(state.current.dropLast())
            case .createNew: state.new = String(state.new.dropLast())
            case .confirmNew: state.confirm = String(state.confirm.dropLast())
            case .success: break
            }
            return nil

        case .finished(.success):
            state = ChangePasscodeState(step: .success)
            return nil

        case .finished(.failure(let error)):
            state.isLoading = false
            state.confirm = ""
            state.new = ""
            switch error {
            case .wrongCurrent(let left):
                state.current = ""
                state.step = .enterCurrent
                state.failure = .wrongCurrent(attemptsLeft: left)
            case .lockedOut(let after):
                state.current = ""
                state.step = .enterCurrent
                state.failure = .lockedOut(retryAfter: after)
            case .weakNew:
                state.step = .createNew
                state.failure = .weakNew
            case .sameAsCurrent:
                state.step = .createNew
                state.failure = .sameAsCurrent
            case .network:
                state.step = .createNew
                state.failure = .network
            }
            return nil
        }
    }
}
