import BorderlessNetworking
import SnapshotTesting
import SwiftUI
import XCTest
@testable import Borderless

/// Visual regression across all four languages. Ge'ez script runs 20-40%
/// wider than Latin, so each case also renders at a large Dynamic Type
/// size; text must wrap, never truncate or clip.
///
/// Reference images are recorded on iPhone 16 / iOS 18.6 (the CI
/// destination); record new ones by running with `SNAPSHOT_RECORD=1`.
@MainActor
final class OnboardingSnapshotTests: XCTestCase {
    private let size = CGSize(width: 393, height: 852)

    override func invokeTest() {
        let recording = ProcessInfo.processInfo.environment["SNAPSHOT_RECORD"] == "1"
        withSnapshotTesting(record: recording ? .all : .missing) { super.invokeTest() }
    }

    private func snapshot(
        _ state: OnboardingState,
        named name: String,
        dynamicType: DynamicTypeSize = .large,
        file: StaticString = #filePath,
        testName: String = #function,
        line: UInt = #line
    ) {
        let model = OnboardingViewModel(identity: StubIdentityClient(latency: .zero), state: state)
        let view = OnboardingFlowView(model: model)
            .environment(\.dynamicTypeSize, dynamicType)
            .frame(width: size.width, height: size.height)
        assertSnapshot(
            of: UIHostingController(rootView: view),
            as: .image(on: .init(safeArea: .init(top: 47, left: 0, bottom: 34, right: 0), size: size, traits: .init()), precision: 1, perceptualPrecision: 0.98),
            named: name, file: file, testName: testName, line: line
        )
    }

    func testWelcomeInEveryLanguage() {
        for language in AppLanguage.allCases {
            snapshot(OnboardingState(step: .welcome, language: language), named: language.localeIdentifier)
        }
    }

    func testSignedInShellAndLockInAmharic() {
        let store = InMemoryStoreForSnapshots()
        let model = AppModel(store: store, biometrics: DeniedBiometrics(), identity: StubIdentityClient(latency: .zero), splashDuration: .zero)
        for (view, name) in [
            (AnyView(HomeView().environment(\.locale, Locale(identifier: "am"))), "home.am"),
            (AnyView(SettingsView(model: model).environment(\.locale, Locale(identifier: "am"))), "settings.am"),
        ] {
            let hosted = view.frame(width: size.width, height: size.height)
            assertSnapshot(
                of: UIHostingController(rootView: hosted),
                as: .image(on: .init(safeArea: .init(top: 47, left: 0, bottom: 34, right: 0), size: size, traits: .init()), precision: 1, perceptualPrecision: 0.98),
                named: name
            )
        }
    }

    func testLanguageStepInEveryLanguage() {
        for language in AppLanguage.allCases {
            snapshot(OnboardingState(step: .language, language: language), named: language.localeIdentifier)
        }
    }

    func testLanguageStepAtLargeTextInEveryLanguage() {
        for language in AppLanguage.allCases {
            snapshot(OnboardingState(step: .language, language: language), named: language.localeIdentifier, dynamicType: .accessibility1)
        }
    }

    func testPinStepWithErrorInEveryLanguage() {
        for language in AppLanguage.allCases {
            snapshot(
                OnboardingState(step: .createPIN, language: language, pin: "48", failure: .weakPIN),
                named: language.localeIdentifier
            )
        }
    }

    func testOTPStepInAmharicAndTigrinya() {
        for language in [AppLanguage.amharic, .tigrinya] {
            snapshot(
                OnboardingState(step: .otp, language: language, identifier: "+31612345678", code: "12", failure: .invalidCode),
                named: language.localeIdentifier
            )
        }
    }
}

private final class InMemoryStoreForSnapshots: SessionStore, @unchecked Sendable {
    func load() -> StoredSession? { nil }
    func save(_ session: StoredSession) throws {}
    func clear() {}
}

private struct DeniedBiometrics: BiometricAuthenticator {
    func authenticate(reason: String) async -> BiometricResult { .cancelled }
}
