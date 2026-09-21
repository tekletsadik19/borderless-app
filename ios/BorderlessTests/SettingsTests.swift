import BorderlessNetworking
import XCTest
@testable import Borderless

private final class Store: SessionStore, @unchecked Sendable {
    var value: StoredSession?
    func load() -> StoredSession? { value }
    func save(_ session: StoredSession) throws { value = session }
    func clear() { value = nil }
}

private struct Biometrics: BiometricAuthenticator {
    func authenticate(reason: String) async -> BiometricResult { .success }
}

private struct DenyingPermissions: PermissionsClient {
    func requestBiometrics() async -> Bool { false }
    func requestNotifications() async -> Bool { false }
}

@MainActor
final class SettingsTests: XCTestCase {
    private func model(store: Store, permissions: any PermissionsClient = GrantingPermissionsClient()) -> AppModel {
        AppModel(store: store, biometrics: Biometrics(), identity: StubIdentityClient(latency: .zero), permissions: permissions, splashDuration: .zero)
    }

    private func signedIn(_ store: Store, biometrics: Bool) async -> AppModel {
        store.value = StoredSession(userID: "u1", languageRaw: AppLanguage.english.rawValue, biometricsEnabled: biometrics, verification: .verified)
        let model = model(store: store)
        await model.start()
        return model
    }

    func testTurningFaceIDOnAsksTheSystemAndIsSaved() async {
        let store = Store()
        let model = await signedIn(store, biometrics: false)
        let result = await model.setBiometrics(true)
        XCTAssertTrue(result)
        XCTAssertEqual(model.session?.biometricsEnabled, true)
        XCTAssertEqual(store.value?.biometricsEnabled, true)
    }

    func testFaceIDStaysOffWhenTheSystemPromptIsDenied() async {
        let store = Store()
        store.value = StoredSession(userID: "u1", languageRaw: AppLanguage.english.rawValue, biometricsEnabled: false, verification: .verified)
        let denied = model(store: store, permissions: DenyingPermissions())
        await denied.start()
        let result = await denied.setBiometrics(true)
        XCTAssertFalse(result)
        XCTAssertEqual(store.value?.biometricsEnabled, false)
    }

    func testTurningFaceIDOffNeedsNoPrompt() async {
        let store = Store()
        let model = await signedIn(store, biometrics: true)
        let result = await model.setBiometrics(false)
        XCTAssertFalse(result)
        XCTAssertEqual(store.value?.biometricsEnabled, false)
    }

    func testSessionsSavedBeforeProfileFieldsExistedStillLoad() throws {
        let old = #"{"userID":"u1","languageRaw":1,"biometricsEnabled":true,"verification":"verified"}"#
        let session = try JSONDecoder().decode(StoredSession.self, from: Data(old.utf8))
        XCTAssertNil(session.firstName)
        XCTAssertNil(session.phone)
        XCTAssertEqual(session.userID, "u1")
    }

    func testHeaderShowsAPersonUntilTheAccountHasAName() {
        let anonymous = ProfileHeader(name: "Your account", hasName: false, phone: nil, verification: .verified) {}
        XCTAssertNil(anonymous.initials)
        let named = ProfileHeader(name: "Tekle Tesfa", phone: nil, verification: .verified) {}
        XCTAssertEqual(named.initials, "TT")
    }
}
