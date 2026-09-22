import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class ChatPayTests: XCTestCase {
    private var recipients: [Recipient] { StubRecipientsClient.demoRecipients }

    func testEachRecipientHasAThreadListedByRecency() async throws {
        let client = StubChatPayClient(recipients: recipients)
        let threads = try await client.threads()
        XCTAssertEqual(threads.count, recipients.count)
        try await client.send("Hi", threadID: threads.last!.id, id: "m1")
        let after = try await client.threads()
        XCTAssertEqual(after.first?.id, threads.last!.id, "the thread just messaged moves to the front")
    }

    func testSendingPersistsAndGetsASimulatedReply() async throws {
        let model = ChatPayThreadViewModel(client: StubChatPayClient(recipients: recipients), transfers: StubTransfersClient(), recipientID: recipients[0].id)
        await model.load()
        model.draft = "Where are you sending it from?"
        await model.sendDraft()
        let messages = model.thread?.messages ?? []
        XCTAssertEqual(messages.count, 2)
        guard case .text(let mine) = messages[0], case .text(let reply) = messages[1] else { return XCTFail() }
        XCTAssertTrue(mine.isMine)
        XCTAssertFalse(reply.isMine)
    }

    func testBlankDraftIsIgnored() async throws {
        let model = ChatPayThreadViewModel(client: StubChatPayClient(recipients: recipients), transfers: StubTransfersClient(), recipientID: recipients[0].id)
        await model.load()
        model.draft = "   "
        XCTAssertFalse(model.canSend)
        await model.sendDraft()
        XCTAssertEqual(model.thread?.messages.count ?? 0, 0)
    }

    func testRetryingTheSameMessageIdNeverDuplicates() async throws {
        let client = StubChatPayClient(recipients: recipients)
        let thread = try await client.thread(for: recipients[0].id)
        try await client.send("Hello", threadID: thread.id, id: "same")
        try await client.send("Hello", threadID: thread.id, id: "same")
        let after = try await client.thread(for: recipients[0].id)
        XCTAssertEqual(after.messages.filter { $0.id == "same" }.count, 1)
    }

    func testCreatingATransferPostsALiveCardIntoThatRecipientsThread() async throws {
        let people = recipients
        let deps = SendDependencies(
            quotes: StubQuotesClient(latency: .zero), recipients: StubRecipientsClient(latency: .zero, seed: people),
            transfers: StubTransfersClient(step: .milliseconds(1)), wallet: StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)]),
            chatPay: StubChatPayClient(recipients: people)
        )
        let model = SendViewModel(deps: deps)
        model.send(.recipientsLoaded(.success(people)))
        model.send(.sourceSelected(.eur))
        for digit in [1, 0, 0] { model.send(.amountDigit(digit)) }
        try? await Task.sleep(for: .milliseconds(400)) // quote fetch (debounced)
        model.send(.continueFromAmount)
        model.send(.selectRecipient(people[0]))
        try? await Task.sleep(for: .milliseconds(200)) // rate lock
        model.send(.purposeSelected(.family))
        model.send(.payInSelected(.wallet))
        model.send(.continueFromDetails)
        model.send(.acknowledgeRisk(true))
        model.send(.confirmSend)
        try? await Task.sleep(for: .milliseconds(600)) // create transfer + post card
        let thread = try await deps.chatPay.thread(for: people[0].id)
        XCTAssertTrue(thread.messages.contains { if case .transferCard = $0 { return true } else { return false } })
    }

    func testPostingTheSameTransferCardTwiceIsIgnored() async throws {
        let client = StubChatPayClient(recipients: recipients)
        await client.postTransferCard(transferID: "t1", recipientID: recipients[0].id)
        await client.postTransferCard(transferID: "t1", recipientID: recipients[0].id)
        let thread = try await client.thread(for: recipients[0].id)
        XCTAssertEqual(thread.messages.count, 1)
    }
}
