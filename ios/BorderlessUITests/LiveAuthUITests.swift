import XCTest

/// Drives the real app against the real identity service (docker compose).
/// Opt-in: it needs `tools/live-auth-ui-test.sh`, which starts a watcher that
/// copies the one-time code from the service log to a file, as an SMS would
/// deliver it. Skipped when that watcher is not running.
final class LiveAuthUITests: XCTestCase {
    private let codeFile = "/tmp/borderless-live-otp.txt"
    private let enabledFlag = "/tmp/borderless-live-otp.enabled"

    private func tapDigits(_ app: XCUIApplication, _ digits: String) {
        for digit in digits { app.buttons[String(digit)].tap() }
    }

    func testSignUpAgainstTheRealBackend() throws {
        try XCTSkipUnless(FileManager.default.fileExists(atPath: enabledFlag), "run tools/live-auth-ui-test.sh")
        try? FileManager.default.removeItem(atPath: codeFile)

        let app = XCUIApplication()
        app.launchArguments = ["-UITEST_RESET_SESSION", "-UITEST_FRESH_DEVICE", "-UITEST_FAKE_PERMISSIONS", "-AUTH_BASE_URL", "http://127.0.0.1:8081"]
        app.launch()

        XCTAssertTrue(app.buttons["Create account"].waitForExistence(timeout: 5))
        app.buttons["Create account"].tap()
        let phone = app.textFields["Phone number"]
        XCTAssertTrue(phone.waitForExistence(timeout: 3))
        phone.typeText("6" + String(format: "%08d", Int(Date().timeIntervalSince1970 * 1000) % 100_000_000))
        app.buttons["Continue"].tap()
        XCTAssertTrue(app.staticTexts["Enter the code"].waitForExistence(timeout: 5))

        // A wrong code is refused by the server and the user stays on the code screen.
        let codeField = app.textFields.firstMatch
        codeField.typeText("000000")
        XCTAssertTrue(app.staticTexts["Enter the code"].waitForExistence(timeout: 3))

        // The failed verification clears the field asynchronously. Do not
        // type the real code while that request is still in flight: the
        // reducer intentionally ignores a second submit while isLoading.
        let cleared = expectation(for: NSPredicate(format: "value == %@", ""), evaluatedWith: codeField)
        wait(for: [cleared], timeout: 5)

        // The real code arrives out of band.
        var code = ""
        for _ in 0..<40 where code.isEmpty {
            code = ((try? String(contentsOfFile: codeFile, encoding: .utf8)) ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if code.isEmpty { Thread.sleep(forTimeInterval: 0.25) }
        }
        XCTAssertEqual(code.count, 6, "the watcher did not deliver a code")
        codeField.typeText(code)

        // The server accepted the code and the new-account passcode step opens.
        XCTAssertTrue(app.staticTexts["Create a passcode"].waitForExistence(timeout: 15))
        tapDigits(app, "482915")
        XCTAssertTrue(app.staticTexts["Confirm your passcode"].waitForExistence(timeout: 3))
        tapDigits(app, "482915")

        // SetPin succeeded server-side (device bound, session issued): onboarding moves on.
        XCTAssertTrue(app.staticTexts["Tell us about you"].waitForExistence(timeout: 10))
    }
}
