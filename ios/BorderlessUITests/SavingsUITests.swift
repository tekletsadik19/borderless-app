import XCTest

/// Savings, end to end against the simulated services: the same taps a person
/// makes, from Home to a balance that has changed.
final class SavingsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ extra: String...) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-DEBUG_SEED_SESSION", "-UITEST_FAKE_PERMISSIONS"] + extra
        app.launch()
        return app
    }

    /// The Savings balance card reads "Savings balance, €600.00, ...".
    private func balance(_ app: XCUIApplication, _ amount: String) -> XCUIElement {
        app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", amount)).firstMatch
    }

    private func move(_ app: XCUIApplication, open button: String, euros: String) {
        app.buttons[button].tap()
        let field = app.textFields["0"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText(euros)
        app.buttons["savings-confirm"].tap()
        // The move ends on a confirmation that says where the money is now.
        let done = app.buttons["Done"]
        XCTAssertTrue(done.waitForExistence(timeout: 10), "a finished move shows a confirmation")
        done.tap()
    }

    func testAddingThenWithdrawingChangesTheSavingsBalance() {
        let app = launch("-DEBUG_OPEN_SAVINGS")
        XCTAssertTrue(balance(app, "€500.00").waitForExistence(timeout: 10), "the demo saver starts with €500.00")

        move(app, open: "savings-open-add", euros: "100")
        XCTAssertTrue(balance(app, "€600.00").waitForExistence(timeout: 10), "adding €100 raises it to €600.00")

        move(app, open: "savings-open-withdraw", euros: "50")
        XCTAssertTrue(balance(app, "€550.00").waitForExistence(timeout: 10), "withdrawing €50 leaves €550.00")
    }

    func testTheConfirmationNamesTheAmountAndTheNewBalance() {
        let app = launch("-DEBUG_OPEN_SAVINGS")
        XCTAssertTrue(balance(app, "€500.00").waitForExistence(timeout: 10))
        app.buttons["savings-open-add"].tap()
        let field = app.textFields["0"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        app.buttons["100"].tap()   // the one-tap amount
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'a year'")).firstMatch.waitForExistence(timeout: 5), "a preview says what it would earn")
        app.buttons["savings-confirm"].tap()
        XCTAssertTrue(app.staticTexts["€100.00 added to Savings"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Your Savings balance is now €600.00."].exists)
    }

    func testTheSavingsCardOnHomeOpensSavings() {
        let app = launch()
        let card = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Savings'")).firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 10), "Home shows a Savings card under the wallet")
        card.tap()
        XCTAssertTrue(app.staticTexts["Earn while your money waits."].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Add to Savings"].exists)
    }

    func testTheAddButtonOnTheEarningCardGoesStraightToTheAddPage() {
        let app = launch()
        let add = app.buttons["savings-home-add"]
        XCTAssertTrue(add.waitForExistence(timeout: 10), "the earning card has an Add button")
        add.tap()
        XCTAssertTrue(app.textFields["0"].waitForExistence(timeout: 5), "it opens the add page, not the Savings overview")
        XCTAssertTrue(app.staticTexts["Moves from your balance. You can take it back any time."].exists)
    }

    func testTheInvitationShowsWhatAnAmountEarnsAndStartsWithIt() {
        let app = launch("-DEBUG_SAVINGS_EMPTY", "-UITEST_RESET_PROMO")
        XCTAssertTrue(app.staticTexts["Put idle money to work"].waitForExistence(timeout: 10))
        // €100 is picked first: 100.00 at 3.00% is about 3.00 a year.
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS '€3.00 a year'")).firstMatch.exists)
        app.buttons["€500.00"].tap()
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS '€15.00 a year'")).firstMatch.waitForExistence(timeout: 3), "choosing 500 changes the figure")
        app.buttons["Start saving"].tap()
        let field = app.textFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertEqual(field.value as? String, "500", "the chosen amount is already typed in")
    }

    func testTheInvitationCardOpensSavingsAndCanBeDismissed() {
        let app = launch("-DEBUG_SAVINGS_EMPTY", "-UITEST_RESET_PROMO")
        let invitation = app.staticTexts["Put idle money to work"]
        XCTAssertTrue(invitation.waitForExistence(timeout: 10), "a saver with nothing in Savings sees the invitation on Home")
        app.buttons["Dismiss"].firstMatch.tap()
        XCTAssertTrue(invitation.waitForNonExistence(timeout: 5), "dismissing removes it")
    }

    func testAnEmptySavingsAccountInvitesTheFirstDeposit() {
        let app = launch("-DEBUG_OPEN_SAVINGS", "-EMPTY_STATE")
        XCTAssertTrue(app.staticTexts["Put idle money to work"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["Withdraw"].exists, "there is nothing to withdraw yet")
    }
}
