import XCTest

/// Drives the real app through onboarding. Screenshots are attached at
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
        app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_FAKE_PERMISSIONS", "-UITEST_FAKE_APPLE"]
        app.launch()
        return app
    }

    private func enterPhoneAndCode(_ app: XCUIApplication, intent: String) {
        XCTAssertTrue(app.buttons[intent].waitForExistence(timeout: 5))
        app.buttons[intent].tap()
        let phone = app.textFields["Phone number"]
        XCTAssertTrue(phone.waitForExistence(timeout: 3))
        phone.typeText("612345678")
        app.buttons["Continue"].tap()
        XCTAssertTrue(app.staticTexts["Enter the code"].waitForExistence(timeout: 3))
        app.textFields.firstMatch.typeText("123456")
    }

    private func tapDigits(_ app: XCUIApplication, _ digits: String) {
        for digit in digits { app.buttons[String(digit)].tap() }
    }

    private func createPasscode(_ app: XCUIApplication, _ digits: String = "482915") {
        XCTAssertTrue(app.staticTexts["Create a passcode"].waitForExistence(timeout: 5) || app.staticTexts["Set a new passcode"].exists)
        tapDigits(app, digits)
        XCTAssertTrue(app.staticTexts["Confirm your passcode"].waitForExistence(timeout: 3))
        tapDigits(app, digits)
    }

    private func fillDetails(_ app: XCUIApplication, lastName: String = "Tesfaye") {
        XCTAssertTrue(app.staticTexts["Tell us about you"].waitForExistence(timeout: 5))
        shot("details-empty")
        // The fields hand focus to each other (Next key, then DD -> MM -> YYYY),
        // so type straight through exactly as a person would.
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        app.typeText("Selam\n")
        app.typeText("\(lastName)\n")
        // Wait for focus (and the number pad) to arrive before typing the date.
        let date = app.textFields["Date of birth"]
        XCTAssertTrue(date.waitForExistence(timeout: 3))
        let focused = XCTNSPredicateExpectation(predicate: NSPredicate(format: "hasKeyboardFocus == true"), object: date)
        XCTAssertEqual(XCTWaiter().wait(for: [focused], timeout: 3), .completed)
        app.typeText("14031990")
        let formatted = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == '14031990'"), object: date)
        XCTAssertEqual(XCTWaiter().wait(for: [formatted], timeout: 3), .completed, "every digit must arrive; got \(String(describing: date.value))")
        shot("details-filled")
        app.buttons["Continue"].tap()
    }

    private func verifyIdentity(_ app: XCUIApplication) {
        XCTAssertTrue(app.buttons["Verify now"].waitForExistence(timeout: 5))
        shot("kyc-1-intro")
        app.buttons["Verify now"].tap()
        XCTAssertTrue(app.staticTexts["Choose your document"].waitForExistence(timeout: 3))
        shot("kyc-2-document-type")
        app.buttons["Passport"].tap()
        XCTAssertTrue(app.staticTexts["Photograph your document"].waitForExistence(timeout: 5))
        shot("kyc-3-capture-document")
        app.buttons["Take photo"].tap()
        XCTAssertTrue(app.staticTexts["Take a selfie"].waitForExistence(timeout: 5))
        shot("kyc-4-selfie")
        app.buttons["Take photo"].tap()
        XCTAssertTrue(app.staticTexts["Checking your details"].waitForExistence(timeout: 5))
        shot("kyc-5-checking")
        XCTAssertTrue(app.staticTexts["You're verified"].waitForExistence(timeout: 10))
        shot("kyc-6-result")
        app.buttons["Continue"].tap()
    }

    func testCreateAccountVerifyThenLogInWithForgottenPasscode() throws {
        let app = launch()
        XCTAssertTrue(app.buttons["Create account"].waitForExistence(timeout: 5))
        shot("01-welcome")
        // Review the welcome screen in Amharic too, then return to English.
        app.buttons["Language"].tap()
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "አማርኛ")).firstMatch.tap()
        XCTAssertTrue(app.buttons["መለያ ይክፈቱ"].waitForExistence(timeout: 3))
        shot("02-welcome-amharic")
        app.buttons["ቋንቋ"].tap()
        app.buttons["English"].tap()
        XCTAssertTrue(app.buttons["Create account"].waitForExistence(timeout: 3))

        enterPhoneAndCode(app, intent: "Create account")
        createPasscode(app)
        fillDetails(app)
        verifyIdentity(app)

        XCTAssertTrue(app.buttons["Turn on Face ID"].waitForExistence(timeout: 5))
        shot("03-face-id")
        app.buttons["Turn on Face ID"].tap()
        XCTAssertTrue(app.buttons["Allow notifications"].waitForExistence(timeout: 3))
        app.buttons["Allow notifications"].tap()

        XCTAssertTrue(app.tabBars.firstMatch.waitForExistence(timeout: 5))
        shot("04-home-verified")
        app.tabBars.buttons["Settings"].tap()
        // Sign out is the last row; scroll to the very end so nothing (the tab bar) covers it.
        let signOut = app.buttons["Sign out"]
        for _ in 0..<4 { app.swipeUp(velocity: .fast) }
        XCTAssertTrue(signOut.waitForHittable(timeout: 3))
        signOut.tap()
        // Signing out asks first: the confirmation is the last "Sign out" button on screen.
        let confirm = app.buttons.matching(NSPredicate(format: "label == 'Sign out'"))
        XCTAssertTrue(confirm.element(boundBy: 1).waitForExistence(timeout: 3))
        let target = confirm.allElementsBoundByIndex.last { $0.isHittable } ?? confirm.allElementsBoundByIndex.last!
        target.tap()

        // Returning user who forgot the passcode.
        enterPhoneAndCode(app, intent: "Log in")
        XCTAssertTrue(app.staticTexts["Enter your passcode"].waitForExistence(timeout: 5))
        shot("05-passcode-enter-with-forgot")
        app.buttons["Forgot passcode?"].tap()
        XCTAssertTrue(app.staticTexts["Set a new passcode"].waitForExistence(timeout: 3))
        shot("06-passcode-reset")
        createPasscode(app, "907153")
        XCTAssertTrue(app.buttons["Turn on Face ID"].waitForExistence(timeout: 5))
    }

    func testSignInWithAppleThenSkipVerification() throws {
        let app = launch()
        XCTAssertTrue(app.buttons["Continue with Apple"].waitForExistence(timeout: 5))
        app.buttons["Continue with Apple"].tap()
        createPasscode(app)
        fillDetails(app)
        XCTAssertTrue(app.buttons["Not now"].waitForExistence(timeout: 5))
        app.buttons["Not now"].tap()
        XCTAssertTrue(app.buttons["Turn on Face ID"].waitForExistence(timeout: 5))
        app.buttons["Not now"].tap()
        XCTAssertTrue(app.buttons["Not now"].waitForExistence(timeout: 3))
        app.buttons["Not now"].tap()
        XCTAssertTrue(app.tabBars.firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Verify your identity"].exists, "a skipped verification is flagged on Home")
        shot("07-home-needs-verification")
    }
}

final class LaunchPerformanceUITests: XCTestCase {
    /// Cold launch to first interactive screen. Run with `make ios-ui-test`; the
    /// average is printed in the test log. Watch for regressions after adding
    /// startup work.
    func testColdLaunchTime() throws {
        measure(metrics: [XCTApplicationLaunchMetric()]) {
            let app = XCUIApplication()
            app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_FAKE_PERMISSIONS", "-UITEST_FAKE_APPLE"]
            app.launch()
        }
    }
}

private extension XCUIElement {
    func waitForHittable(timeout: TimeInterval) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline { if isHittable { return true }; Thread.sleep(forTimeInterval: 0.2) }
        return isHittable
    }
}
