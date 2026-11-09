import XCTest

/// Drives the real app against the real identity, wallet and Savings services
/// (docker compose `--profile savings`): sign up, top up the wallet, then move
/// part of it into Savings, which takes it out of the same ledger account.
/// Opt-in, like `LiveAuthUITests`: it needs a watcher that copies the
/// one-time code from the identity log to `/tmp/borderless-live-otp.txt`,
/// and the flag file `/tmp/borderless-live-otp.enabled`. Skipped otherwise.
final class LiveSavingsUITests: XCTestCase {
    private let codeFile = "/tmp/borderless-live-otp.txt"
    private let enabledFlag = "/tmp/borderless-live-otp.enabled"

    override func setUp() { continueAfterFailure = false }

    private func tapDigits(_ app: XCUIApplication, _ digits: String) {
        for digit in digits { app.buttons[String(digit)].tap() }
    }

    func testDepositThroughTheRealSavingsService() throws {
        try XCTSkipUnless(FileManager.default.fileExists(atPath: enabledFlag), "needs the live OTP watcher")
        try? FileManager.default.removeItem(atPath: codeFile)

        let app = XCUIApplication()
        app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_RESET_PROMO", "-UITEST_FAKE_PERMISSIONS", "-DEBUG_OPEN_ADD_MONEY", "100",
                               "-AUTH_BASE_URL", "http://127.0.0.1:8081", "-SAVINGS_BASE_URL", "http://127.0.0.1:8082",
                               "-WALLET_BASE_URL", "http://127.0.0.1:8083"]
        app.launch()

        // Sign up.
        XCTAssertTrue(app.buttons["Create account"].waitForExistence(timeout: 5))
        app.buttons["Create account"].tap()
        let phone = app.textFields["Phone number"]
        XCTAssertTrue(phone.waitForExistence(timeout: 3))
        phone.typeText("6" + String(format: "%08d", Int(Date().timeIntervalSince1970 * 1000) % 100_000_000))
        app.buttons["Continue"].tap()
        XCTAssertTrue(app.staticTexts["Enter the code"].waitForExistence(timeout: 5))
        var code = ""
        for _ in 0..<80 where code.isEmpty {
            code = ((try? String(contentsOfFile: codeFile, encoding: .utf8)) ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if code.isEmpty { Thread.sleep(forTimeInterval: 0.25) }
        }
        XCTAssertEqual(code.count, 6, "the watcher did not deliver a code")
        app.textFields.firstMatch.typeText(code)
        XCTAssertTrue(app.staticTexts["Create a passcode"].waitForExistence(timeout: 8))
        tapDigits(app, "482915")
        XCTAssertTrue(app.staticTexts["Confirm your passcode"].waitForExistence(timeout: 3))
        tapDigits(app, "482915")

        // Details, then skip verification and the optional permissions.
        XCTAssertTrue(app.staticTexts["Tell us about you"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        app.typeText("Selam\n")
        app.typeText("Tesfaye\n")
        let date = app.textFields["Date of birth"]
        XCTAssertTrue(date.waitForExistence(timeout: 3))
        let focused = XCTNSPredicateExpectation(predicate: NSPredicate(format: "hasKeyboardFocus == true"), object: date)
        XCTAssertEqual(XCTWaiter().wait(for: [focused], timeout: 3), .completed)
        app.typeText("14031990")
        app.buttons["Continue"].tap()
        for _ in 0..<3 {
            let notNow = app.buttons["Not now"]
            if notNow.waitForExistence(timeout: 6) { notNow.tap() }
        }

        // Add money opens with 100 typed (-DEBUG_OPEN_ADD_MONEY). A brand-new wallet is
        // empty, so top it up first: the real wallet service collects from the simulated
        // bank and credits the ledger.
        let addMoney = app.buttons["Add €100.00"]
        XCTAssertTrue(addMoney.waitForExistence(timeout: 15), "Add money should open with 100 typed")
        addMoney.tap()
        XCTAssertTrue(app.staticTexts["€100.00 added"].waitForExistence(timeout: 20), "the real wallet should settle the top-up")
        XCTAssertTrue(app.staticTexts["Your EUR balance is now €100.00."].exists, "a new user's balance is exactly what was added")
        app.buttons["Done"].tap()

        // Now Savings. A new saver sees a quiet invitation at the bottom of Home: open it,
        // add EUR 50. The deposit comes out of that same ledger wallet.
        let invitation = app.buttons["savings-invitation"]
        XCTAssertTrue(invitation.waitForExistence(timeout: 15), "Home invites a saver once the wallet holds money")
        invitation.tap()
        let addToSavings = app.buttons["savings-open-add"]
        XCTAssertTrue(addToSavings.waitForExistence(timeout: 10))
        addToSavings.tap()
        XCTAssertTrue(app.staticTexts["In your balance: €100.00"].waitForExistence(timeout: 10), "Savings sees the wallet's real balance")
        let field = app.textFields["0"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("50")
        app.buttons["savings-confirm"].tap()
        Thread.sleep(forTimeInterval: 3)
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.lifetime = .keepAlways
        add(shot)

        XCTAssertTrue(app.staticTexts["€50.00 added to Savings"].waitForExistence(timeout: 20), "the real service should settle the deposit")
        XCTAssertTrue(app.staticTexts["Your Savings balance is now €50.00."].exists)
    }
}
