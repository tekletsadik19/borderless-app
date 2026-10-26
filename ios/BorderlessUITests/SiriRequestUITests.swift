import XCTest

/// What an intent leaves behind: the app opens the front of a flow. The
/// launch argument files the same `SiriRequest` the intents do, so this
/// covers everything from the bridge to the screen (not Siri itself).
final class SiriRequestUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    private func launch(_ request: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-UITEST_FAKE_PERMISSIONS", "-DEBUG_SEED_SESSION", "-DEBUG_SIRI", request]
        app.launch()
        return app
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    func testSendRequestOpensSendWithThePersonAlreadyChosen() {
        let app = launch("send:demo-mom")
        XCTAssertTrue(app.staticTexts["You send"].waitForExistence(timeout: 10))
        for digit in "50" { app.buttons[String(digit)].tap() }
        let next = app.buttons["Continue"]
        let enabled = XCTNSPredicateExpectation(predicate: NSPredicate(format: "isEnabled == true"), object: next)
        XCTAssertEqual(XCTWaiter().wait(for: [enabled], timeout: 5), .completed)
        next.tap()
        // The recipient picker is skipped: straight to Review (purpose is picked there).
        // Review names Mom's account holder (Home behind it only says "Mom"), and
        // the money still waits for the final tap.
        XCTAssertTrue(app.staticTexts["Review your transfer"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Tigist Alemu'")).firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Send €50.00"].exists)
        shot("review-for-mom")
    }

    func testSendWithAnAmountGoesStraightToReview() {
        // "Send 50 euros to Mom": the amount and person arrive together.
        let app = launch("send:demo-mom:50")
        XCTAssertTrue(app.staticTexts["Review your transfer"].waitForExistence(timeout: 15))
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Tigist Alemu'")).firstMatch.waitForExistence(timeout: 5))
        // Review, not a sent transfer: the money still waits for the final tap.
        XCTAssertTrue(app.buttons["Send €50.00"].exists)
        shot("review-for-mom-with-amount")
    }

    func testAddMoneyRequestOpensAddMoney() {
        let app = launch("addMoney")
        XCTAssertTrue(app.buttons["Add money"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Bank transfer (SEPA Instant)"].exists)
    }

    func testRateAlertsRequestOpensRateAlerts() {
        let app = launch("rateAlerts")
        XCTAssertTrue(app.staticTexts["Rate alerts"].waitForExistence(timeout: 10))
    }
}
