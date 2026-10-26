import XCTest

/// On a wide screen (an unfolded Duo, laid out by `-DEBUG_DUO`) Send shows the
/// recipients beside the amount: pick someone, type, Continue, and Review comes
/// next with the recipient step skipped.
final class DuoSendUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testPickingARecipientBesideTheAmountGoesStraightToReview() {
        let app = XCUIApplication()
        // `send:none` opens Send with nobody chosen.
        app.launchArguments = ["-UITEST_FAKE_PERMISSIONS", "-DEBUG_SEED_SESSION", "-DEBUG_SIRI", "send:none", "-DEBUG_DUO", "innerLandscape"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Who are you sending to?"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["You send"].exists)
        app.buttons.containing(NSPredicate(format: "label CONTAINS 'Mom'")).firstMatch.tap()
        for digit in "50" { app.buttons[String(digit)].tap() }
        let next = app.buttons["Continue"]
        let enabled = XCTNSPredicateExpectation(predicate: NSPredicate(format: "isEnabled == true"), object: next)
        XCTAssertEqual(XCTWaiter().wait(for: [enabled], timeout: 5), .completed)
        next.tap()
        XCTAssertTrue(app.staticTexts["Review your transfer"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Tigist Alemu'")).firstMatch.waitForExistence(timeout: 5))
    }
}
