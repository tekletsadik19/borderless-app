import XCTest

/// Where things sit on Home: the money card first, what needs attention right
/// under it, the person-by-person shortcuts next, and offers like the invite
/// last. Positions, not pixels: each assertion is "this is above that".
final class HomeLayoutUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ extra: String...) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-DEBUG_SEED_SESSION", "-UITEST_FAKE_PERMISSIONS"] + extra
        app.launch()
        return app
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    func testBalanceIsFirstAndTheInviteIsLast() {
        let app = launch()
        let balance = app.staticTexts["Total balance"]
        XCTAssertTrue(balance.waitForExistence(timeout: 10))
        let request = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'asked for'")).firstMatch
        XCTAssertTrue(request.waitForExistence(timeout: 5))
        let sendAgain = app.staticTexts["Send again"]
        XCTAssertTrue(sendAgain.exists)
        // The balance card is above the request, which is above Send again.
        XCTAssertLessThan(balance.frame.minY, request.frame.minY)
        XCTAssertLessThan(request.frame.minY, sendAgain.frame.minY)

        // The invite is below everything a sender came to do: scroll to it.
        let invite = app.staticTexts["Bring your family along"]
        for _ in 0..<6 where !invite.isHittable { app.swipeUp() }
        XCTAssertTrue(invite.exists)
        shot("invite-last")
        XCTAssertGreaterThan(invite.frame.minY, app.staticTexts["More ways to send"].frame.minY)
    }

    func testVerifyCardSitsBelowTheBalanceWithAFullWidthButton() {
        let app = launch("-DEBUG_VERIFICATION", "notStarted")
        let balance = app.staticTexts["Total balance"]
        XCTAssertTrue(balance.waitForExistence(timeout: 10))
        let title = app.staticTexts["Verify your identity"]
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        XCTAssertLessThan(balance.frame.minY, title.frame.minY)
        let button = app.buttons["Verify now"]
        XCTAssertTrue(button.exists)
        // Wider than the text column: the button spans the card.
        XCTAssertGreaterThan(button.frame.width, 280)
        shot("verify-card")
    }
}
