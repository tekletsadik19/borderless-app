@testable import Borderless
import BorderlessNetworking
import Testing

struct RateAlertsTests {

    // MARK: - Reducer: loading

    @Test func loadedPopulatesState() {
        var state = RateAlertsState()
        let alerts = [
            RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                      targetRate: 170, currentRate: 165, isActive: true, createdAt: .now),
        ]
        let history = RateHistory(pair: "EUR/ETB", points: [], low: 160, high: 170, current: 165)
        RateAlerts.reduce(&state, .loaded(alerts, history))
        #expect(state.phase == .loaded)
        #expect(state.alerts.count == 1)
        #expect(state.history?.current == 165)
    }

    @Test func loadFailedSetsPhase() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .loadFailed)
        #expect(state.phase == .failed)
    }

    // MARK: - Reducer: create / edit

    @Test func startCreateOpensSheet() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .startCreate)
        #expect(state.isCreating)
        #expect(state.editingAlert == nil)
        #expect(state.targetRateText.isEmpty)
    }

    @Test func startEditPopulatesRate() {
        var state = RateAlertsState()
        let alert = RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                              targetRate: 170, currentRate: 165, isActive: true, createdAt: .now)
        RateAlerts.reduce(&state, .startEdit(alert))
        #expect(state.isCreating)
        #expect(state.editingAlert == alert)
        #expect(state.targetRateText == "170.0")
    }

    @Test func setTargetRate() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .setTargetRate("172.5"))
        #expect(state.targetRateText == "172.5")
        #expect(state.parsedTargetRate == 172.5)
        #expect(state.canSave)
    }

    @Test func invalidRateCannotSave() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .setTargetRate("abc"))
        #expect(state.parsedTargetRate == nil)
        #expect(!state.canSave)
    }

    @Test func emptyRateCannotSave() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .setTargetRate(""))
        #expect(!state.canSave)
    }

    @Test func cancelEditResetsSheet() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .startCreate)
        RateAlerts.reduce(&state, .setTargetRate("170"))
        RateAlerts.reduce(&state, .cancelEdit)
        #expect(!state.isCreating)
        #expect(state.editingAlert == nil)
        #expect(state.targetRateText.isEmpty)
    }

    // MARK: - Reducer: CRUD results

    @Test func savedInsertsNewAlert() {
        var state = RateAlertsState()
        let alert = RateAlert(id: "new", sendCurrency: "EUR", receiveCurrency: "ETB",
                              targetRate: 170, currentRate: 165, isActive: true, createdAt: .now)
        state.isCreating = true
        RateAlerts.reduce(&state, .saved(alert))
        #expect(state.alerts.count == 1)
        #expect(state.alerts.first?.id == "new")
        #expect(!state.isCreating)
    }

    @Test func savedUpdatesExistingAlert() {
        var state = RateAlertsState()
        let original = RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                                 targetRate: 170, currentRate: 165, isActive: true, createdAt: .now)
        state.alerts = [original]
        state.isCreating = true
        let updated = RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                                targetRate: 175, currentRate: 165, isActive: true, createdAt: .now)
        RateAlerts.reduce(&state, .saved(updated))
        #expect(state.alerts.count == 1)
        #expect(state.alerts.first?.targetRate == 175)
    }

    @Test func deletedRemovesAlert() {
        var state = RateAlertsState()
        state.alerts = [
            RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                      targetRate: 170, currentRate: 165, isActive: true, createdAt: .now),
            RateAlert(id: "a2", sendCurrency: "EUR", receiveCurrency: "ETB",
                      targetRate: 160, currentRate: 165, isActive: false, createdAt: .now),
        ]
        RateAlerts.reduce(&state, .deleted("a1"))
        #expect(state.alerts.count == 1)
        #expect(state.alerts.first?.id == "a2")
    }

    @Test func saveFailedSetsFlag() {
        var state = RateAlertsState()
        RateAlerts.reduce(&state, .saveFailed)
        #expect(state.saveFailed)
    }

    // MARK: - Model properties

    @Test func alertProperties() {
        let alert = RateAlert(id: "a1", sendCurrency: "EUR", receiveCurrency: "ETB",
                              targetRate: 170, currentRate: 165, isActive: true, createdAt: .now)
        #expect(alert.pairLabel == "EUR → ETB")
        #expect(!alert.isTriggered)

        let triggered = RateAlert(id: "a2", sendCurrency: "EUR", receiveCurrency: "ETB",
                                  targetRate: 160, currentRate: 165, isActive: true, createdAt: .now)
        #expect(triggered.isTriggered)
    }

    // MARK: - View model

    @Test @MainActor func viewModelLoads() async {
        let model = RateAlertsViewModel(client: StubRateAlertsClient(latency: .zero))
        await model.load()
        #expect(model.state.phase == .loaded)
        #expect(model.state.alerts.count == 2)
        #expect(model.state.history != nil)
    }

    @Test @MainActor func viewModelCreate() async {
        let model = RateAlertsViewModel(client: StubRateAlertsClient(latency: .zero))
        await model.load()
        model.send(.startCreate)
        model.send(.setTargetRate("175"))
        await model.save()
        #expect(model.state.alerts.count == 3) // 2 original + 1 new
        #expect(!model.state.isCreating)
    }

    @Test @MainActor func viewModelDelete() async {
        let model = RateAlertsViewModel(client: StubRateAlertsClient(latency: .zero))
        await model.load()
        let alert = model.state.alerts.first!
        await model.delete(alert)
        #expect(!model.state.alerts.contains(where: { $0.id == alert.id }))
    }
}
