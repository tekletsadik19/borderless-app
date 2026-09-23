import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class CashPickupTests: XCTestCase {
    private func client(seed: [Recipient] = []) -> StubRecipientsClient { StubRecipientsClient(latency: .zero, seed: seed) }

    func testPickingALocationAndNameConfirmsWithoutANetworkCheck() {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.selectRail(.cashPickup)
        XCTAssertEqual(editor.nameCheck, .idle, "nothing confirmed until a location and a name are given")
        editor.selectPickupLocation(.addisAbabaBole)
        XCTAssertEqual(editor.reference, "addisAbabaBole")
        editor.pickupRecipientName = "Tigist Alemu"
        XCTAssertEqual(editor.nameCheck, .found("Tigist Alemu"))
        XCTAssertEqual(editor.resolvedName, "Tigist Alemu")
    }

    func testSwitchingAwayFromCashPickupClearsPickupState() {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.selectRail(.cashPickup)
        editor.selectPickupLocation(.mekelle)
        editor.pickupRecipientName = "Dawit Bekele"
        editor.selectRail(.telebirr)
        XCTAssertEqual(editor.reference, "")
        XCTAssertEqual(editor.nameCheck, .idle)
        editor.selectRail(.cashPickup)
        XCTAssertNil(editor.pickupLocation)
        XCTAssertEqual(editor.pickupRecipientName, "")
    }

    func testSavingACashPickupRecipientSkipsTheNameMismatchGuard() async throws {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.selectRail(.cashPickup)
        editor.selectPickupLocation(.hawassa)
        editor.pickupRecipientName = "Hana Girma"
        editor.displayName = "Auntie"
        await editor.settle()
        XCTAssertTrue(editor.canSave)
        let result = await editor.save()
        let saved = try XCTUnwrap(result)
        XCTAssertEqual(saved.rail, .cashPickup)
        XCTAssertEqual(saved.accountReference, CashPickupLocation.hawassa.rawValue)
        XCTAssertEqual(saved.resolvedName, "Hana Girma")
        XCTAssertEqual(saved.displayName, "Auntie")
    }

    func testMaskedAccountShowsThePickupLocationNotDigits() {
        let recipient = Recipient(id: "r", rail: .cashPickup, accountReference: CashPickupLocation.adama.rawValue, displayName: "Uncle", resolvedName: "Yonas Haile")
        XCTAssertEqual(recipient.maskedAccount, "Cash pickup · Adama")
    }

    func testCreatingATransferToACashPickupRecipientGeneratesAPickupCode() async throws {
        let recipient = Recipient(id: "r", rail: .cashPickup, accountReference: CashPickupLocation.bahirDar.rawValue, displayName: "Grandma", resolvedName: "Meron Assefa")
        let quotes = StubQuotesClient(latency: .zero)
        let quote = try await quotes.lockRate(quoteID: (try await quotes.getQuote(send: .eur(20_000))).id)
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let transfer = try await transfers.create(idempotencyKey: "k1", quote: quote, recipient: recipient, purpose: .family, payIn: .wallet)
        let code = try XCTUnwrap(transfer.pickupCode)
        XCTAssertTrue(code.hasPrefix("BL-"))
        XCTAssertEqual(code.count, 9)
    }

    func testATransferToAnOrdinaryRailHasNoPickupCode() async throws {
        let recipient = Recipient(id: "r", rail: .telebirr, accountReference: "911223344", displayName: "Mom", resolvedName: "Tigist Alemu")
        let quotes = StubQuotesClient(latency: .zero)
        let quote = try await quotes.lockRate(quoteID: (try await quotes.getQuote(send: .eur(20_000))).id)
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let transfer = try await transfers.create(idempotencyKey: "k2", quote: quote, recipient: recipient, purpose: .family, payIn: .wallet)
        XCTAssertNil(transfer.pickupCode)
    }
}
