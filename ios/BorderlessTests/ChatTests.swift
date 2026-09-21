import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class ChatTests: XCTestCase {
    private func model(failures: Int = 0, store: any ChatStore = MemoryChatStore(), transferID: String? = nil) -> ChatViewModel {
        ChatViewModel(client: StubChatClient(failures: failures, latency: .milliseconds(3)), store: store, transferID: transferID)
    }

    func testStartsWithAPersonGreeting() {
        let chat = model()
        XCTAssertEqual(chat.messages.count, 1)
        XCTAssertEqual(chat.messages[0].sender, .agent)
    }

    func testSendingDeliversAndGetsAReply() async {
        let chat = model()
        chat.draft = "Where is my money?"
        await chat.sendDraft()
        XCTAssertEqual(chat.messages.map(\.sender), [.agent, .user, .agent])
        XCTAssertEqual(chat.messages[1].delivery, .sent)
        XCTAssertEqual(chat.draft, "")
    }

    func testBlankDraftIsIgnored() async {
        let chat = model()
        chat.draft = "   "
        XCTAssertFalse(chat.canSend)
        await chat.sendDraft()
        XCTAssertEqual(chat.messages.count, 1)
    }

    func testFailedSendCanBeRetried() async {
        let chat = model(failures: 1)
        chat.draft = "Hello"
        await chat.sendDraft()
        XCTAssertEqual(chat.messages.last?.delivery, .failed)
        await chat.retry(chat.messages.last!)
        XCTAssertEqual(chat.messages.first { $0.sender == .user }?.delivery, .sent)
        XCTAssertEqual(chat.messages.last?.sender, .agent)
    }

    func testTransferContextTravelsWithMessagesAndReply() async {
        let chat = model(transferID: "abcd1234-xyz")
        chat.draft = "Late"
        await chat.sendDraft()
        XCTAssertEqual(chat.messages[1].transferID, "abcd1234-xyz")
        XCTAssertTrue(chat.messages[2].text.contains("ABCD1234"))
    }

    func testConversationSurvivesARestart() async {
        let store = MemoryChatStore()
        let first = model(store: store)
        first.draft = "Hi"
        await first.sendDraft()
        XCTAssertEqual(model(store: store).messages.count, 3)
    }
}
