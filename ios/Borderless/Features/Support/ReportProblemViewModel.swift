import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class ReportProblemViewModel {
    private(set) var state: ReportProblemState
    private let client: any SupportClient

    init(client: any SupportClient = StubSupportClient(), transferID: String? = nil, state: ReportProblemState? = nil) {
        self.client = client
        self.state = state ?? ReportProblemState(transferID: transferID)
    }

    func send(_ action: ReportProblemAction) { state = ReportProblemState.reduce(state, action) }

    func submit() async {
        send(.submit)
        guard state.isSubmitting, let report = state.report else { return }
        do { send(.submitted(try await client.submit(report, idempotencyKey: state.idempotencyKey))) } catch { send(.submitFailed) }
    }
}
