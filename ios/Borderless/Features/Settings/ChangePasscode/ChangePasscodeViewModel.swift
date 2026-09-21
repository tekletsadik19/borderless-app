import BorderlessNetworking
import Observation

@MainActor @Observable
final class ChangePasscodeViewModel {
    private(set) var state: ChangePasscodeState
    private let identity: any IdentityClient

    init(identity: any IdentityClient, state: ChangePasscodeState = ChangePasscodeState()) {
        self.identity = identity
        self.state = state
    }

    func send(_ action: ChangePasscodeAction) {
        guard let effect = ChangePasscode.reduce(&state, action) else { return }
        switch effect {
        case .submit(let current, let new):
            Task {
                let result: Result<Void, ChangePasscodeError>
                do {
                    try await identity.changePasscode(current: current, new: new)
                    result = .success(())
                } catch let error as ChangePasscodeError {
                    result = .failure(error)
                } catch {
                    result = .failure(.network)
                }
                send(.finished(result))
            }
        }
    }
}
