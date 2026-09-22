import BorderlessNetworking
import Observation

@MainActor @Observable
final class RateAlertsViewModel {
    private(set) var state = RateAlertsState()
    private let client: any RateAlertsClient

    init(client: any RateAlertsClient = StubRateAlertsClient()) {
        self.client = client
    }

    func send(_ action: RateAlertsAction) {
        RateAlerts.reduce(&state, action)
    }

    func load() async {
        state.phase = .loading
        do {
            async let alertsTask = client.alerts()
            async let historyTask = client.history(sendCurrency: "EUR", receiveCurrency: "ETB", days: 30)
            let (alerts, history) = try await (alertsTask, historyTask)
            send(.loaded(alerts, history))
        } catch {
            send(.loadFailed)
        }
    }

    func save() async {
        guard let targetRate = state.parsedTargetRate else { return }
        do {
            if let editing = state.editingAlert {
                let updated = try await client.update(id: editing.id, targetRate: targetRate)
                send(.saved(updated))
            } else {
                let created = try await client.create(sendCurrency: "EUR", receiveCurrency: "ETB", targetRate: targetRate)
                send(.saved(created))
            }
        } catch {
            send(.saveFailed)
        }
    }

    func delete(_ alert: RateAlert) async {
        do {
            try await client.delete(id: alert.id)
            send(.deleted(alert.id))
        } catch {
            send(.deleteFailed)
        }
    }
}
