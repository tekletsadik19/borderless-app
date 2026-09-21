import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class RecipientsTests: XCTestCase {
    private func client(seed: [Recipient] = []) -> StubRecipientsClient { StubRecipientsClient(latency: .zero, seed: seed) }
    private let mom = StubRecipientsClient.demoRecipients[0]

    // MARK: stub client

    func testRenameKeepsTheAccountAndConfirmedName() async throws {
        let stub = client(seed: [mom])
        let renamed = try await stub.rename(id: mom.id, displayName: "Mama")
        XCTAssertEqual(renamed.displayName, "Mama")
        XCTAssertEqual(renamed.accountReference, mom.accountReference)
        XCTAssertEqual(renamed.resolvedName, mom.resolvedName)
        let list = try await stub.list()
        XCTAssertEqual(list.map(\.displayName), ["Mama"])
    }

    func testRemoveDeletesAndUnknownIdsAreNotFound() async throws {
        let stub = client(seed: [mom])
        try await stub.remove(id: mom.id)
        let list = try await stub.list()
        XCTAssertTrue(list.isEmpty)
        do { try await stub.remove(id: "nope"); XCTFail("should throw") } catch { XCTAssertEqual(error as? RecipientError, .notFound) }
        do { _ = try await stub.rename(id: "nope", displayName: "x"); XCTFail("should throw") } catch { XCTAssertEqual(error as? RecipientError, .notFound) }
    }

    func testTheSameAccountCannotBeSavedTwice() async throws {
        let stub = client()
        let name = try XCTUnwrap(StubRecipientsClient.resolvedName(for: "911223344"))
        _ = try await stub.add(rail: .telebirr, accountReference: "911223344", displayName: "Mom", confirmedResolvedName: name)
        do {
            _ = try await stub.add(rail: .telebirr, accountReference: "911223344", displayName: "Again", confirmedResolvedName: name)
            XCTFail("should throw")
        } catch {
            XCTAssertEqual(error as? RecipientError, .duplicate)
        }
        // Same number on another rail is a different account.
        _ = try await stub.add(rail: .mpesa, accountReference: "911223344", displayName: "Mom M-Pesa", confirmedResolvedName: name)
    }

    // MARK: editor

    func testTypingANumberChecksTheNameAndFiltersNonDigits() async {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.setReference("91 12-23a344")
        XCTAssertEqual(editor.reference, "911223344")
        XCTAssertEqual(editor.nameCheck, .checking)
        await editor.settle()
        XCTAssertEqual(editor.nameCheck, .found(StubRecipientsClient.resolvedName(for: "911223344")!))
    }

    func testTooShortNumbersAreNotChecked() {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.setReference("9112233")
        XCTAssertEqual(editor.nameCheck, .idle)
    }

    func testUnknownAccountsAreNotFoundAndCannotBeSaved() async {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.setReference("911223300")
        await editor.settle()
        XCTAssertEqual(editor.nameCheck, .notFound)
        editor.displayName = "Someone"
        XCTAssertFalse(editor.canSave)
    }

    func testSaveNeedsAConfirmedNameAndANickname() async {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.setReference("911223344")
        await editor.settle()
        XCTAssertFalse(editor.canSave, "no nickname yet")
        editor.displayName = "   "
        XCTAssertFalse(editor.canSave, "blank nickname")
        editor.displayName = " Mom "
        XCTAssertTrue(editor.canSave)
        let saved = await editor.save()
        XCTAssertEqual(saved?.displayName, "Mom", "trimmed")
        XCTAssertEqual(saved?.accountReference, "911223344")
    }

    func testAlreadySavedAccountIsCaughtBeforeAnyNetworkCall() {
        let editor = RecipientEditorModel(client: client(), existing: [mom])
        editor.setReference(mom.accountReference)
        XCTAssertEqual(editor.failure, .duplicate("Mom"))
        XCTAssertEqual(editor.nameCheck, .idle)
        XCTAssertFalse(editor.canSave)
    }

    func testChangingTheRailRechecksAndAStaleAnswerIsIgnored() async {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.setReference("911223344")
        editor.setReference("911223355")
        await editor.settle()
        XCTAssertEqual(editor.nameCheck, .found(StubRecipientsClient.resolvedName(for: "911223355")!), "shows the answer for the current number only")
        editor.selectRail(.mpesa)
        XCTAssertEqual(editor.nameCheck, .checking)
    }

    func testNicknameIsCappedAtFortyCharacters() {
        let editor = RecipientEditorModel(client: client(), existing: [])
        editor.displayName = String(repeating: "a", count: 60)
        XCTAssertEqual(editor.displayName.count, RecipientEditorModel.maximumNameLength)
    }

    // MARK: stats

    func testStatsCountOnlyDeliveredTransfersAndFindTheLatest() {
        func transfer(_ id: String, _ status: TransferStatus, daysAgo: Double, name: String = "Mom") -> Transfer {
            Transfer(id: id, status: status, send: .eur(10_000), receive: .etb(1_600_000), recipientName: name, createdAt: Date(timeIntervalSinceNow: -daysAgo * 86_400))
        }
        let list = [transfer("a", .completed, daysAgo: 10), transfer("b", .refunded, daysAgo: 2), transfer("c", .completed, daysAgo: 30), transfer("d", .completed, daysAgo: 1, name: "Hana")]
        let stats = RecipientStats.summarize(mom, in: list)
        XCTAssertEqual(stats.completedCount, 2)
        XCTAssertEqual(stats.last?.id, "b", "the most recent attempt, whatever its outcome")
        XCTAssertEqual(RecipientStats.summarize(StubRecipientsClient.demoRecipients[2], in: list).completedCount, 1)
        XCTAssertNil(RecipientStats.summarize(StubRecipientsClient.demoRecipients[1], in: list).last)
    }
}
