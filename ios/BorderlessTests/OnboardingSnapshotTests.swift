import BorderlessNetworking
import SnapshotTesting
import SwiftUI
import XCTest
@testable import Borderless

/// Visual regression for every onboarding screen in all four languages.
/// Ge'ez script runs 20-40% wider and taller than Latin, so each language
/// is rendered, and the welcome screen also at large Dynamic Type.
///
/// References are recorded on iPhone 16 / iOS 18.6 (the CI destination);
/// re-record after an intentional UI change with `SNAPSHOT_RECORD=1`.
@MainActor
final class OnboardingSnapshotTests: XCTestCase {
    private let size = CGSize(width: 393, height: 852)
    private let netherlands = Country(regionCode: "NL", dialCode: "31", nameKey: "NL")

    override func invokeTest() {
        let recording = ProcessInfo.processInfo.environment["SNAPSHOT_RECORD"] == "1"
        withSnapshotTesting(record: recording ? .all : .missing) { super.invokeTest() }
    }

    private func snapshot(
        _ state: OnboardingState,
        named name: String,
        dynamicType: DynamicTypeSize = .large,
        testName: String = #function
    ) {
        let model = OnboardingViewModel(identity: StubIdentityClient(latency: .zero), state: state)
        let view = OnboardingFlowView(model: model)
            .environment(\.locale, Locale(identifier: state.language.localeIdentifier))
            .environment(\.dynamicTypeSize, dynamicType)
            .environment(\.autofocusFields, false)
            .frame(width: size.width, height: size.height)
        assertSnapshot(
            of: UIHostingController(rootView: view),
            as: .image(on: .init(safeArea: .init(top: 47, left: 0, bottom: 34, right: 0), size: size, traits: .init(userInterfaceStyle: .light)), precision: 1, perceptualPrecision: 0.98),
            named: name, testName: testName
        )
    }

    private func forEachLanguage(_ make: (AppLanguage) -> OnboardingState, dynamicType: DynamicTypeSize = .large, testName: String = #function) {
        for language in AppLanguage.allCases {
            snapshot(make(language), named: language.localeIdentifier, dynamicType: dynamicType, testName: testName)
        }
    }

    func testWelcome() { forEachLanguage { OnboardingState(step: .welcome, language: $0, country: self.netherlands) } }
    func testWelcomeAtLargeText() { forEachLanguage({ OnboardingState(step: .welcome, language: $0, country: self.netherlands) }, dynamicType: .accessibility1) }
    func testPhone() { forEachLanguage { OnboardingState(step: .phone, language: $0, country: self.netherlands, phone: "612345678") } }

    func testCode() {
        forEachLanguage { OnboardingState(step: .code, language: $0, country: self.netherlands, phone: "612345678", code: "12", failure: .invalidCode) }
    }

    func testPasscodeWithError() {
        forEachLanguage { OnboardingState(step: .createPasscode, language: $0, passcode: "48", failure: .weakPasscode) }
    }

    func testConfirmPasscode() {
        forEachLanguage { OnboardingState(step: .confirmPasscode, language: $0, passcode: "482915", confirmPasscode: "48") }
    }

    func testFaceIDOptIn() { forEachLanguage { OnboardingState(step: .biometrics, language: $0) } }
}
