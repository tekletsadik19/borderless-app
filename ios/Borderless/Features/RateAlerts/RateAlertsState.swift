import BorderlessNetworking
import Foundation

/// Pure state for the rate alerts list + create/edit.
struct RateAlertsState: Equatable {
    enum Phase: Equatable { case loading, loaded, failed }

    var phase: Phase = .loading
    var alerts: [RateAlert] = []
    var history: RateHistory?

    // Create / edit sheet
    var editingAlert: RateAlert?
    var isCreating: Bool = false
    var targetRateText: String = ""
    var saveFailed: Bool = false

    /// The current rate from history or from the first alert.
    var currentRate: Double {
        history?.current ?? alerts.first?.currentRate ?? StubRateAlertsClient.currentRate
    }

    var parsedTargetRate: Double? {
        Double(targetRateText.replacingOccurrences(of: ",", with: "."))
    }

    var canSave: Bool {
        guard let rate = parsedTargetRate else { return false }
        return rate > 0 && !targetRateText.isEmpty
    }
}

enum RateAlertsAction: Equatable {
    // Data loading
    case loaded([RateAlert], RateHistory?)
    case loadFailed

    // Create / edit
    case startCreate
    case startEdit(RateAlert)
    case setTargetRate(String)
    case cancelEdit

    // Results
    case saved(RateAlert)
    case saveFailed
    case deleted(String)
    case deleteFailed
}

enum RateAlerts {
    static func reduce(_ state: inout RateAlertsState, _ action: RateAlertsAction) {
        switch action {
        case .loaded(let alerts, let history):
            state.phase = .loaded
            state.alerts = alerts
            state.history = history

        case .loadFailed:
            state.phase = .failed

        case .startCreate:
            state.isCreating = true
            state.editingAlert = nil
            state.targetRateText = ""
            state.saveFailed = false

        case .startEdit(let alert):
            state.isCreating = true
            state.editingAlert = alert
            state.targetRateText = String(format: "%.1f", alert.targetRate)
            state.saveFailed = false

        case .setTargetRate(let text):
            state.targetRateText = text

        case .cancelEdit:
            state.isCreating = false
            state.editingAlert = nil
            state.targetRateText = ""
            state.saveFailed = false

        case .saved(let alert):
            state.isCreating = false
            state.saveFailed = false
            if let index = state.alerts.firstIndex(where: { $0.id == alert.id }) {
                state.alerts[index] = alert
            } else {
                state.alerts.insert(alert, at: 0)
            }
            state.editingAlert = nil
            state.targetRateText = ""

        case .saveFailed:
            state.saveFailed = true

        case .deleted(let id):
            state.alerts.removeAll { $0.id == id }

        case .deleteFailed:
            break // silently keep the alert in the list
        }
    }
}
