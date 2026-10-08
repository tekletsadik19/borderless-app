import BorderlessNetworking
import XCTest
@testable import Borderless

private final class MemoryStore: SessionStore, @unchecked Sendable {
    var value: StoredSession?
    func load() -> StoredSession? { value }
    func save(_ session: StoredSession) throws { value = session }
    func clear() { value = nil }
}

private struct FakeBiometrics: BiometricAuthenticator {
    func authenticate(reason: String) async -> BiometricResult { .success }
}

@MainActor
final class SiriIntentsTests: XCTestCase {
    private func makeModel(store: MemoryStore) -> AppModel {
        AppModel(
            store: store,
            biometrics: FakeBiometrics(),
            identity: StubIdentityClient(latency: .zero),
            permissions: GrantingPermissionsClient(),
            sendDependencies: .stubs(arguments: []),
            splashDuration: .zero
        )
    }

    private func signedIn() -> MemoryStore {
        let store = MemoryStore()
        store.value = StoredSession(userID: "u1", languageRaw: AppLanguage.english.rawValue, biometricsEnabled: false, verification: .verified)
        return store
    }

    // MARK: Who Siri may see

    func testSiriSeesNobodyBeforeSignIn() async {
        let model = makeModel(store: MemoryStore())
        let recipients = await model.recipientsForSystem()
        XCTAssertTrue(recipients.isEmpty)
    }

    func testSiriSeesSavedRecipientsEvenBeforeTheAppHasStarted() async {
        // The system can launch the app just to resolve "Mom", before start() has run.
        let model = makeModel(store: signedIn())
        XCTAssertEqual(model.phase, .launching)
        let names = await model.recipientsForSystem().map(\.displayName)
        XCTAssertEqual(Set(names), Set(StubRecipientsClient.demoRecipients.map(\.displayName)))
    }

    // MARK: Entity lookup

    func testEntityQueryFindsByNameOrAccountHolder() async throws {
        let model = makeModel(store: signedIn())
        SiriBridge.shared.attach(model)
        let query = RecipientQuery()
        let byNickname = try await query.entities(matching: "mom")
        XCTAssertEqual(byNickname.map(\.name), ["Mom"])
        let byHolder = try await query.entities(matching: "Dawit")
        XCTAssertEqual(byHolder.map(\.id), ["demo-dawit"])
        let none = try await query.entities(matching: "nobody")
        XCTAssertTrue(none.isEmpty)
    }

    func testEntityDoesNotExposeTheAccountNumber() {
        let entity = RecipientEntity(StubRecipientsClient.demoRecipients[0])
        let shown = "\(entity.displayRepresentation)"
        XCTAssertFalse(shown.contains("911223344"))
    }

    // MARK: Opening flows

    func testRequestIsHandedToTheModel() {
        let model = makeModel(store: signedIn())
        SiriBridge.shared.attach(model)
        SiriBridge.shared.open(.send(recipientID: "demo-mom"))
        XCTAssertEqual(model.pendingSiriRequest, .send(recipientID: "demo-mom"))
    }

    func testRequestBeforeTheModelExistsIsKeptUntilItAttaches() {
        let bridge = SiriBridge()
        bridge.open(.addMoney)
        let model = makeModel(store: signedIn())
        XCTAssertNil(model.pendingSiriRequest)
        bridge.attach(model)
        XCTAssertEqual(model.pendingSiriRequest, .addMoney)
    }

    func testSignOutDropsAPendingRequest() {
        let model = makeModel(store: signedIn())
        model.pendingSiriRequest = .rateAlerts
        model.signOut()
        XCTAssertNil(model.pendingSiriRequest)
    }

    // MARK: Staying in step

    func testChangedRecipientsAreReportedOnce() async {
        let model = makeModel(store: signedIn())
        var reports: [[String]] = []
        model.send.onRecipientsChanged = { reports.append($0.map(\.id)) }
        await model.send.loadRecipientsIfNeeded()
        XCTAssertEqual(reports.count, 1)
        XCTAssertEqual(reports.first?.count, StubRecipientsClient.demoRecipients.count)
        // An unrelated action must not re-index.
        model.send.send(.amountDigit(5))
        XCTAssertEqual(reports.count, 1)
    }

    // MARK: Rates

    func testRateComesFromTheQuotesClient() async {
        let model = makeModel(store: signedIn())
        SiriBridge.shared.attach(model)
        let rate = await SiriBridge.shared.rate(for: .usd)
        XCTAssertEqual(rate, Currency.usd.etbRate)
    }
}
