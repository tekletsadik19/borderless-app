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
            permissions: GrantingPermissionsClient(),
            splashDuration: .zero
        )
    }

    private func saved(language: AppLanguage = .english, biometrics: Bool = true) -> StoredSession {
        StoredSession(userID: "u1", languageRaw: language.rawValue, biometricsEnabled: biometrics, verification: .verified)
    }

    func testFirstLaunchGoesToOnboarding() async {
        let model = makeModel(store: MemoryStore())
        XCTAssertEqual(model.phase, .launching)
        await model.start()
        XCTAssertEqual(model.phase, .onboarding)
    }

    func testReturningUserWithFaceIDIsLockedInTheirLanguage() async {
        let store = MemoryStore()
        store.value = saved(language: .amharic)
        let model = makeModel(store: store)
        await model.start()
        XCTAssertEqual(model.phase, .locked)
        XCTAssertEqual(model.language, .amharic)
    }

    func testUserWhoDeclinedFaceIDOpensStraightIntoTheApp() async {
        let store = MemoryStore()
        store.value = saved(biometrics: false)
        let model = makeModel(store: store)
        await model.start()
        XCTAssertEqual(model.phase, .main)
    }

    func testUnlockSucceedsOnlyWithBiometrics() async {
        let store = MemoryStore()
        store.value = saved()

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
        store.value = saved(language: .amharic)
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
        store.value = saved()
        let model = makeModel(store: store)
        await model.start()
        model.changeLanguage(.tigrinya)
        XCTAssertEqual(store.value?.language, .tigrinya)
        XCTAssertEqual(model.language, .tigrinya)
    }

    func testLanguageChosenOnWelcomeAppliesToTheWholeApp() async {
        let model = makeModel(store: MemoryStore())
        await model.start()
        model.onboarding.send(.selectLanguage(.afaanOromo))
        XCTAssertEqual(model.language, .afaanOromo)
    }

    func testNewAccountFlowEndsInTheAppWithSavedSession() async throws {
        let store = MemoryStore()
        let model = makeModel(store: store)
        await model.start()
        let vm = model.onboarding!
        try await createAccount(vm, model: model)
        XCTAssertEqual(store.value?.language, .afaanOromo)
        XCTAssertEqual(store.value?.biometricsEnabled, true)
        XCTAssertEqual(store.value?.verification, .verified, "the stub vendor approves and the result is remembered")
        XCTAssertEqual(model.phase, .main)
    }

    func testSkippingVerificationIsRememberedSoHomeCanNudge() async throws {
        let store = MemoryStore()
        let model = makeModel(store: store)
        await model.start()
        let vm = model.onboarding!
        vm.send(.getStarted(.signUp))
        vm.send(.phoneChanged("612345678"))
        vm.send(.submitPhone)
        try await waitFor { vm.state.step == .code }
        vm.send(.codeChanged(StubIdentityClient.validCode))
        vm.send(.submitCode)
        try await waitFor { vm.state.step == .createPasscode }
        for digit in [4, 8, 2, 9, 1, 5, 4, 8, 2, 9, 1, 5] { vm.send(.passcodeDigit(digit)) }
        try await waitFor { vm.state.step == .personalDetails }
        vm.send(.detailsEdited(OnboardingState.DetailsDraft(firstName: "Selam", lastName: "Tesfaye", day: "14", month: "03", year: "1990", country: Country.all[0])))
        vm.send(.submitDetails(now: Date()))
        try await waitFor { vm.state.step == .kycIntro }
        vm.send(.skipVerification)
        vm.send(.skipBiometrics)
        vm.send(.skipNotifications)
        try await waitFor { model.phase == .main }
        XCTAssertEqual(store.value?.verification, .notStarted)
        XCTAssertEqual(store.value?.biometricsEnabled, false)
    }

    func testReturningUserOnANewDeviceLogsInWithTheirPasscode() async throws {
        let store = MemoryStore()
        let model = makeModel(store: store)
        await model.start()
        try await createAccount(model.onboarding, model: model)
        model.signOut()

        let vm = model.onboarding!
        vm.send(.getStarted(.logIn))
        vm.send(.phoneChanged("612345678"))
        vm.send(.submitPhone)
        try await waitFor { vm.state.step == .code }
        vm.send(.codeChanged(StubIdentityClient.validCode))
        vm.send(.submitCode)
        try await waitFor { vm.state.step == .enterPasscode }
        XCTAssertFalse(vm.state.isNewUser)
        for digit in [4, 8, 2, 9, 1, 5] { vm.send(.passcodeDigit(digit)) }
        try await waitFor { vm.state.step == .biometrics }
    }

    private func createAccount(_ vm: OnboardingViewModel, model: AppModel) async throws {
        vm.send(.selectLanguage(.afaanOromo))
        vm.send(.getStarted(.signUp))
        vm.send(.phoneChanged("612345678"))
        vm.send(.submitPhone)
        try await waitFor { vm.state.step == .code }
        vm.send(.codeChanged(StubIdentityClient.validCode))
        vm.send(.submitCode)
        try await waitFor { vm.state.step == .createPasscode }
        for digit in [4, 8, 2, 9, 1, 5, 4, 8, 2, 9, 1, 5] { vm.send(.passcodeDigit(digit)) }
        try await waitFor { vm.state.step == .personalDetails }
        vm.send(.detailsEdited(OnboardingState.DetailsDraft(firstName: "Selam", lastName: "Tesfaye", day: "14", month: "03", year: "1990", country: Country.all[0])))
        vm.send(.submitDetails(now: Date()))
        try await waitFor { vm.state.step == .kycIntro }
        vm.send(.verifyNow)
        vm.send(.documentSelected(.passport))
        try await waitFor { vm.state.step == .kycCaptureDocument }
        vm.send(.photoCaptured(Data([1])))
        try await waitFor { vm.state.step == .kycSelfie }
        vm.send(.photoCaptured(Data([2])))
        try await waitFor { vm.state.step == .kycResult }
        vm.send(.continueAfterVerification)
        try await waitFor { vm.state.step == .biometrics }
        vm.send(.enableBiometrics)
        try await waitFor { vm.state.step == .notifications }
        vm.send(.enableNotifications)
        try await waitFor { model.phase == .main }
    }

    private func waitFor(timeout: TimeInterval = 3, _ condition: @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while !condition() {
            if Date() > deadline { XCTFail("timed out"); return }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    // MARK: Confirming a money move

    func testMovingMoneyAsksForFaceIDWhenItIsOnAndAllowsItOnlyOnSuccess() async {
        let store = MemoryStore()
        store.value = saved(biometrics: true)
        let approved = makeModel(store: store, biometrics: .success)
        await approved.start()
        let allowed = await approved.confirmMoneyMove(reason: "Confirm")
        XCTAssertTrue(allowed)

        for outcome in [BiometricResult.cancelled, .unavailable] {
            let refused = makeModel(store: store, biometrics: outcome)
            await refused.start()
            let ok = await refused.confirmMoneyMove(reason: "Confirm")
            XCTAssertFalse(ok, "\(outcome) must not let money move")
        }
    }

    func testMovingMoneyAsksNothingWhenFaceIDIsOff() async {
        let store = MemoryStore()
        store.value = saved(biometrics: false)
        // Even a failing authenticator is never asked.
        let model = makeModel(store: store, biometrics: .cancelled)
        await model.start()
        let allowed = await model.confirmMoneyMove(reason: "Confirm")
        XCTAssertTrue(allowed)
    }
}
