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
    let result: BiometricResult
    func authenticate(reason: String) async -> BiometricResult { result }
}

@MainActor
final class AppModelTests: XCTestCase {
    private func makeModel(store: MemoryStore, biometrics: BiometricResult = .success) -> AppModel {
        AppModel(
            store: store,
            biometrics: FakeBiometrics(result: biometrics),
            identity: StubIdentityClient(latency: .zero),
            splashDuration: .zero
        )
    }

    func testFirstLaunchGoesToOnboarding() async {
        let model = makeModel(store: MemoryStore())
        XCTAssertEqual(model.phase, .launching)
        await model.start()
        XCTAssertEqual(model.phase, .onboarding)
    }

    func testReturningUserIsLockedWithTheirLanguage() async {
        let store = MemoryStore()
        store.value = StoredSession(userID: "u1", languageRaw: AppLanguage.amharic.rawValue)
        let model = makeModel(store: store)
        await model.start()
        XCTAssertEqual(model.phase, .locked)
        XCTAssertEqual(model.language, .amharic)
    }

    func testUnlockSucceedsOnlyWithBiometrics() async {
        let store = MemoryStore()
        store.value = StoredSession(userID: "u1", languageRaw: 1)

        let denied = makeModel(store: store, biometrics: .cancelled)
        await denied.start()
        await denied.unlock(reason: "test")
        XCTAssertEqual(denied.phase, .locked)
        XCTAssertTrue(denied.unlockFailed)

        let granted = makeModel(store: store)
        await granted.start()
        await granted.unlock(reason: "test")
        XCTAssertEqual(granted.phase, .main)
    }

    func testUnlockIsIgnoredOutsideTheLockedPhase() async {
        let model = makeModel(store: MemoryStore())
        await model.start()
        await model.unlock(reason: "test")
        XCTAssertEqual(model.phase, .onboarding)
    }

    func testSignOutClearsSessionAndRestartsOnboarding() async {
        let store = MemoryStore()
        store.value = StoredSession(userID: "u1", languageRaw: 2)
        let model = makeModel(store: store)
        await model.start()
        await model.unlock(reason: "test")
        model.signOut()
        XCTAssertNil(store.value)
        XCTAssertEqual(model.phase, .onboarding)
        XCTAssertEqual(model.onboarding.state.step, .welcome)
    }

    func testLanguageChangeIsPersisted() async {
        let store = MemoryStore()
        store.value = StoredSession(userID: "u1", languageRaw: 1)
        let model = makeModel(store: store)
        await model.start()
        model.changeLanguage(.tigrinya)
        XCTAssertEqual(store.value?.language, .tigrinya)
        XCTAssertEqual(model.language, .tigrinya)
    }

    func testCompletingOnboardingSavesSessionAndEntersApp() async throws {
        let store = MemoryStore()
        let model = makeModel(store: store)
        await model.start()
        let vm = model.onboarding!
        vm.send(.getStarted)
        vm.send(.selectLanguage(.afaanOromo))
        vm.send(.continueFromLanguage)
        vm.send(.identifierChanged("+31612345678"))
        vm.send(.submitIdentifier)
        try await waitFor { vm.state.step == .otp }
        vm.send(.codeChanged(StubIdentityClient.validCode))
        vm.send(.submitCode)
        try await waitFor { vm.state.step == .createPIN }
        for digit in [4, 8, 2, 9, 1, 5, 4, 8, 2, 9, 1, 5] { vm.send(.pinDigit(digit)) }
        try await waitFor(timeout: 3) { model.phase == .main }
        XCTAssertEqual(store.value?.language, .afaanOromo)
    }

    private func waitFor(timeout: TimeInterval = 2, _ condition: @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while !condition() {
            if Date() > deadline { XCTFail("timed out"); return }
            try await Task.sleep(for: .milliseconds(20))
        }
    }
}
