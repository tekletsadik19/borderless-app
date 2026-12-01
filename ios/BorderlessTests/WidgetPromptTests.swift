import XCTest
@testable import Borderless

final class WidgetPromptTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testAsksWhenTheWidgetIsMissingAndNeverShown() {
        XCTAssertTrue(WidgetPromptPolicy.shouldPrompt(installed: false, lastShown: nil, now: now))
    }

    func testNeverAsksOnceTheWidgetIsInstalled() {
        XCTAssertFalse(WidgetPromptPolicy.shouldPrompt(installed: true, lastShown: nil, now: now))
    }

    func testLeavesPeopleAloneDuringTheCooldown() {
        let recent = now.addingTimeInterval(-7 * 24 * 60 * 60)
        XCTAssertFalse(WidgetPromptPolicy.shouldPrompt(installed: false, lastShown: recent, now: now))
    }

    func testAsksAgainAfterTheCooldownIfStillMissing() {
        let old = now.addingTimeInterval(-31 * 24 * 60 * 60)
        XCTAssertTrue(WidgetPromptPolicy.shouldPrompt(installed: false, lastShown: old, now: now))
    }
}
