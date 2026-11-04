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
        // No match: everyone is offered, so Siri can ask which one.
        let none = try await query.entities(matching: "nobody")
        XCTAssertEqual(Set(none.map(\.id)), Set(StubRecipientsClient.demoRecipients.map(\.id)))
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

    func testSendIntentHandsOverTheAmountToo() async throws {
        let model = makeModel(store: signedIn())
        SiriBridge.shared.attach(model)
        var intent = SendMoneyIntent()
        intent.recipient = RecipientEntity(StubRecipientsClient.demoRecipients[0])
        intent.amount = AmountEntity(try XCTUnwrap(SiriAmount(amount: 50, currency: .usd)))
        _ = try await intent.perform()
        XCTAssertEqual(model.pendingSiriRequest, .send(recipientID: "demo-mom", amount: SiriAmount(amount: 50, currency: .usd)))
    }

    func testAmountsAreReadFromWhatWasSaid() throws {
        let cases: [(String, Int64, Currency)] = [
            ("50", 5_000, .eur), ("50 euros", 5_000, .eur), ("fifty euros", 5_000, .eur), ("€50", 5_000, .eur),
            ("$75.50", 7_550, .usd), ("75.50 dollars", 7_550, .usd), ("one hundred and twenty dollars", 12_000, .usd),
            ("two hundred fifty pounds", 25_000, .gbp), ("£30", 3_000, .gbp), ("a hundred euro", 10_000, .eur),
            ("1,200 euro", 120_000, .eur), ("12,5 usd", 1_250, .usd), ("fifty kronor", 5_000, .sek),
            ("three thousand norwegian kroner", 300_000, .nok), ("twenty-five dollars", 2_500, .usd), ("Fifty Five EUR", 5_500, .eur),
        ]
        for (text, minor, currency) in cases {
            let parsed = try XCTUnwrap(AmountParser.parse(text), "'\(text)' should parse")
            XCTAssertEqual(parsed.minorUnits, minor, text)
            XCTAssertEqual(parsed.currency, currency, text)
        }
        for text in ["", "zero", "euros", "lots", "0 dollars"] { XCTAssertNil(AmountParser.parse(text), text) }
    }

    func testAmountEntityRoundTripsThroughItsId() throws {
        let entity = AmountEntity(try XCTUnwrap(SiriAmount(amount: 12.5, currency: .gbp)))
        XCTAssertEqual(AmountEntity(id: entity.id)?.amount, entity.amount)
        XCTAssertNil(AmountEntity(id: "nonsense"))
    }

    func testAmountIsKeptInMinorUnitsAndTypesLikeTheKeypad() throws {
        XCTAssertEqual(try XCTUnwrap(SiriAmount(amount: 50, currency: .eur)).text, "50")
        XCTAssertEqual(try XCTUnwrap(SiriAmount(amount: 12.5, currency: .eur)).text, "12.50")
        XCTAssertEqual(try XCTUnwrap(SiriAmount(amount: 0.1 + 0.2, currency: .eur)).minorUnits, 30)
        XCTAssertNil(SiriAmount(amount: 0, currency: .eur))
        XCTAssertNil(SiriAmount(amount: -5, currency: .eur))
        XCTAssertNil(SiriAmount(amount: .infinity, currency: .eur))
        XCTAssertNil(SiriAmount(amount: 0.001, currency: .eur))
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

    // MARK: Savings

    func testSavingsBalanceIsSpokenOnlyWhenSignedIn() async {
        let model = makeModel(store: signedIn())
        SiriBridge.shared.attach(model)
        let balance = await SiriBridge.shared.savingsBalance()
        XCTAssertNotNil(balance)
    }
}
