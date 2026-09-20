import XCTest

/// Drives the real app through the startup flow: create an account, sign
/// out, then log back in as a returning user. Screenshots are attached at
/// every step so layout can be reviewed on any device and OS version.
final class StartupFlowUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_FAKE_PERMISSIONS"]
        app.launch()
        return app
    }

    private func enterPhoneAndCode(_ app: XCUIApplication, intent: String) {
        XCTAssertTrue(app.buttons[intent].waitForExistence(timeout: 5))
        app.buttons[intent].tap()
        let phone = app.textFields["Phone number"]
        XCTAssertTrue(phone.waitForExistence(timeout: 3))
        if intent == "Create account" {
            app.buttons.matching(NSPredicate(format: "value BEGINSWITH '+'")).firstMatch.tap()
            XCTAssertTrue(app.navigationBars.firstMatch.waitForExistence(timeout: 3))
            shot("country-picker")
            app.swipeDown(velocity: .fast)
            XCTAssertTrue(phone.waitForExistence(timeout: 3))
        }
        phone.typeText("612345678")
        shot("phone-filled-\(intent)")
        app.buttons["Continue"].tap()
        XCTAssertTrue(app.staticTexts["Enter the code"].waitForExistence(timeout: 3))
        shot("code-\(intent)")
        app.textFields.firstMatch.typeText("123456")
    }

    private func tapDigits(_ app: XCUIApplication, _ digits: String) {
        for digit in digits { app.buttons[String(digit)].tap() }
    }

    func testCreateAccountThenLogInAgain() throws {
        let app = launch()
        XCTAssertTrue(app.buttons["Create account"].waitForExistence(timeout: 5))
        shot("01-welcome")
        app.swipeLeft()
        shot("02-welcome-page2")

        enterPhoneAndCode(app, intent: "Create account")
        XCTAssertTrue(app.staticTexts["Create a passcode"].waitForExistence(timeout: 5))
        shot("03-passcode-create")
        tapDigits(app, "482915")
        XCTAssertTrue(app.staticTexts["Confirm your passcode"].waitForExistence(timeout: 3))
        tapDigits(app, "482915")

        XCTAssertTrue(app.buttons["Turn on Face ID"].waitForExistence(timeout: 5))
        shot("04-face-id")
        app.buttons["Turn on Face ID"].tap()
        XCTAssertTrue(app.buttons["Allow notifications"].waitForExistence(timeout: 3))
        shot("05-notifications")
        app.buttons["Allow notifications"].tap()

        XCTAssertTrue(app.tabBars.firstMatch.waitForExistence(timeout: 5))
        shot("06-home")
        app.tabBars.buttons["Settings"].tap()
        shot("07-settings")
        app.buttons["Sign out"].tap()

        // Returning user: same phone number, so the server asks for the passcode.
        enterPhoneAndCode(app, intent: "Log in")
        XCTAssertTrue(app.staticTexts["Enter your passcode"].waitForExistence(timeout: 5))
        shot("08-passcode-enter")
        tapDigits(app, "000000")
        XCTAssertTrue(app.staticTexts["That passcode isn't right. Try again."].waitForExistence(timeout: 5))
        shot("09-passcode-wrong")
        tapDigits(app, "482915")
        XCTAssertTrue(app.buttons["Turn on Face ID"].waitForExistence(timeout: 5))
    }
}
