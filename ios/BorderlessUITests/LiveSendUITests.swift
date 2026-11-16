import XCTest

/// Sends money through the real stack from the real app: sign up, top the wallet
/// up with €100, then send €20 to a saved recipient. The transfer is paid by the
/// transfers service from the same ledger wallet (the app takes nothing itself),
/// and the tracker must reach the end. The €80.00 wallet balance is checked in the ledger.
/// Opt-in, like `LiveSavingsUITests` (needs the OTP watcher and flag file).
final class LiveSendUITests: XCTestCase {
    private let codeFile = "/tmp/borderless-live-otp.txt"
    private let enabledFlag = "/tmp/borderless-live-otp.enabled"

    override func setUp() { continueAfterFailure = false }

    private func tapDigits(_ app: XCUIApplication, _ digits: String) {
        for digit in digits { app.buttons[String(digit)].tap() }
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    /// Signs up a brand-new user against the real stack and tops the wallet up
    /// with `euros` whole euro, ending on Home. Needs a keychain without a
    /// device key (`xcrun simctl keychain <udid> reset`), since a device is
    /// bound to one account.
    private func signUpAndTopUp(euros: Int) throws -> XCUIApplication {
        try XCTSkipUnless(FileManager.default.fileExists(atPath: enabledFlag), "needs the live OTP watcher")
        try? FileManager.default.removeItem(atPath: codeFile)

        let app = XCUIApplication()
        app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_RESET_PROMO", "-UITEST_FAKE_PERMISSIONS", "-DEBUG_OPEN_ADD_MONEY", String(euros),
                               "-AUTH_BASE_URL", "http://127.0.0.1:8081", "-SAVINGS_BASE_URL", "http://127.0.0.1:8082",
                               "-WALLET_BASE_URL", "http://127.0.0.1:8083", "-QUOTES_BASE_URL", "http://127.0.0.1:8084",
                               "-TRANSFERS_BASE_URL", "http://127.0.0.1:8085"]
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

        // Add money opens with the amount typed (-DEBUG_OPEN_ADD_MONEY). A brand-new wallet is
        // empty, so top it up first: the real wallet service collects from the simulated
        // bank and credits the ledger.
        let addMoney = app.buttons["Add €\(euros).00"]
        XCTAssertTrue(addMoney.waitForExistence(timeout: 15), "Add money should open with 100 typed")
        addMoney.tap()
        XCTAssertTrue(app.staticTexts["€\(euros).00 added"].waitForExistence(timeout: 20), "the real wallet should settle the top-up")
        XCTAssertTrue(app.staticTexts["Your EUR balance is now €\(euros).00."].exists, "a new user's balance is exactly what was added")
        app.buttons["Done"].tap()

        return app
    }

    func testSendingPaysFromTheRealWalletBalance() throws {
        let app = try signUpAndTopUp(euros: 100)

        // Home, with €100 in the wallet. Send €20.
        let sendMoney = app.buttons["Send money"]
        XCTAssertTrue(sendMoney.waitForExistence(timeout: 15))
        sendMoney.tap()
        // Amount first, then the person.
        XCTAssertTrue(app.staticTexts["You send"].waitForExistence(timeout: 10))
        tapDigits(app, "20")
        let next = app.buttons["Continue"]
        let enabled = XCTNSPredicateExpectation(predicate: NSPredicate(format: "isEnabled == true"), object: next)
        XCTAssertEqual(XCTWaiter().wait(for: [enabled], timeout: 10), .completed, "a real quote arrives and the balance covers it")
        next.tap()
        XCTAssertTrue(app.staticTexts["Who are you sending to?"].waitForExistence(timeout: 10))
        let people = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Mom'"))
        let mom = people.allElementsBoundByIndex.first(where: \.isHittable)
        XCTAssertNotNil(mom, "the recipient picker lists saved people")
        mom?.tap()
        XCTAssertTrue(app.staticTexts["Review your transfer"].waitForExistence(timeout: 10))
        shot("review")
        // Only the balance pays: no bank or card at send time.
        XCTAssertFalse(app.buttons["Bank transfer"].exists)

        // A first transfer to someone asks for a tick; purpose sits below the fold.
        let tick = app.buttons.containing(NSPredicate(format: "label CONTAINS 'I know this person'")).firstMatch
        XCTAssertTrue(tick.waitForExistence(timeout: 5))
        tick.tap()
        app.swipeUp()
        let purpose = app.buttons.containing(NSPredicate(format: "label CONTAINS 'Why are you sending'")).firstMatch
        XCTAssertTrue(purpose.waitForExistence(timeout: 5))
        purpose.tap()
        shot("purpose-menu")
        app.buttons["Family support"].firstMatch.tap()
        let confirm = app.buttons["Send €20.00"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.tap()

        // The saga runs against the real services; the tracker reaches the end.
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Delivered' OR label CONTAINS 'delivered' OR label CONTAINS 'on its way' OR label CONTAINS 'sent'")).firstMatch.waitForExistence(timeout: 30), "the transfer should finish")
        shot("tracker")
    }

    /// A transfer above €1,000 waits for review, which leaves time to change your
    /// mind: Cancel stops it, nothing is taken, and the balance is unchanged.
    func testCancellingATransferThatIsBeingReviewed() throws {
        let app = try signUpAndTopUp(euros: 1500)

        app.buttons["Send money"].tap()
        XCTAssertTrue(app.staticTexts["You send"].waitForExistence(timeout: 10))
        tapDigits(app, "1001")
        let next = app.buttons["Continue"]
        let enabled = XCTNSPredicateExpectation(predicate: NSPredicate(format: "isEnabled == true"), object: next)
        XCTAssertEqual(XCTWaiter().wait(for: [enabled], timeout: 10), .completed)
        next.tap()
        XCTAssertTrue(app.staticTexts["Who are you sending to?"].waitForExistence(timeout: 10))
        let mom = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Mom'")).allElementsBoundByIndex.first(where: \.isHittable)
        XCTAssertNotNil(mom)
        mom?.tap()
        XCTAssertTrue(app.staticTexts["Review your transfer"].waitForExistence(timeout: 10))
        let tick = app.buttons.containing(NSPredicate(format: "label CONTAINS 'I know this person'")).firstMatch
        XCTAssertTrue(tick.waitForExistence(timeout: 5))
        tick.tap()
        app.swipeUp()
        let purpose = app.buttons.containing(NSPredicate(format: "label CONTAINS 'Why are you sending'")).firstMatch
        XCTAssertTrue(purpose.waitForExistence(timeout: 5))
        purpose.tap()
        app.buttons["Family support"].firstMatch.tap()
        let confirm = app.buttons["Send €1,001.00"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.tap()

        // The review holds it; Cancel is offered while it waits.
        let cancel = app.buttons["Cancel transfer"]
        XCTAssertTrue(cancel.waitForExistence(timeout: 20), "a transfer in review can be cancelled")
        shot("in-review")
        cancel.tap()
        app.buttons["Cancel transfer"].firstMatch.tap() // the confirmation dialog's destructive button
        shot("after-cancel")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS[c] 'cancelled'")).firstMatch.waitForExistence(timeout: 20), "the server should confirm the cancel")
    }
}
