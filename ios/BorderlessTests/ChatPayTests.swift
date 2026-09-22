import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class ChatPayTests: XCTestCase {
    private var recipients: [Recipient] { StubRecipientsClient.demoRecipients }

    func testEachRecipientHasAThreadListedByRecency() async throws {
        let client = StubChatPayClient(recipients: recipients, seedDemoRequest: false)
        let threads = try await client.threads()
        XCTAssertEqual(threads.count, recipients.count)
        try await client.send("Hi", threadID: threads.last!.id, id: "m1")
        let after = try await client.threads()
        XCTAssertEqual(after.first?.id, threads.last!.id, "the thread just messaged moves to the front")
    }

    func testSendingPersistsAndGetsASimulatedReply() async throws {
        let model = ChatPayThreadViewModel(client: StubChatPayClient(recipients: recipients, seedDemoRequest: false), transfers: StubTransfersClient(), recipientID: recipients[0].id)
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
        let model = ChatPayThreadViewModel(client: StubChatPayClient(recipients: recipients, seedDemoRequest: false), transfers: StubTransfersClient(), recipientID: recipients[0].id)
        await model.load()
        model.draft = "   "
        XCTAssertFalse(model.canSend)
        await model.sendDraft()
        XCTAssertEqual(model.thread?.messages.count ?? 0, 0)
    }

    func testRetryingTheSameMessageIdNeverDuplicates() async throws {
        let client = StubChatPayClient(recipients: recipients, seedDemoRequest: false)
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
            chatPay: StubChatPayClient(recipients: people, seedDemoRequest: false)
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
        let client = StubChatPayClient(recipients: recipients, seedDemoRequest: false)
        await client.postTransferCard(transferID: "t1", recipientID: recipients[0].id)
        await client.postTransferCard(transferID: "t1", recipientID: recipients[0].id)
        let thread = try await client.thread(for: recipients[0].id)
        XCTAssertEqual(thread.messages.count, 1)
    }
}

@MainActor
final class MoneyRequestTests: XCTestCase {
    private var recipients: [Recipient] { StubRecipientsClient.demoRecipients }

    func testSeededDemoRequestIsPendingAndSurfacesAsPending() async throws {
        let client = StubChatPayClient(recipients: recipients)
        let pending = try await client.pendingRequests()
        XCTAssertEqual(pending.count, 1)
        XCTAssertEqual(pending.first?.recipientID, recipients[0].id)
        XCTAssertEqual(pending.first?.request.status, .pending)
        XCTAssertFalse(pending.first!.request.isMine)
    }

    func testRequestingMoneyAddsAMineRequestToTheThread() async throws {
        let model = ChatPayThreadViewModel(client: StubChatPayClient(recipients: recipients, seedDemoRequest: false), transfers: StubTransfersClient(), recipientID: recipients[0].id)
        await model.load()
        await model.requestMoney(amount: .eur(5_000), purpose: .medical)
        guard case .moneyRequest(let request) = model.thread?.messages.last else { return XCTFail() }
        XCTAssertTrue(request.isMine)
        XCTAssertEqual(request.amount.minorUnits, 5_000)
        XCTAssertEqual(request.status, .pending)
    }

    func testApprovingClearsItFromPendingAndDecliningRecordsTheReason() async throws {
        let client = StubChatPayClient(recipients: recipients)
        let pending = try await client.pendingRequests()
        let request = pending[0].request

        try await client.respond(to: request.id, recipientID: recipients[0].id, approve: true, reason: nil)
        var after = try await client.pendingRequests()
        XCTAssertTrue(after.isEmpty, "an answered request is no longer pending")

        let thread = try await client.thread(for: recipients[0].id)
        guard case .moneyRequest(let updated) = thread.messages.first else { return XCTFail() }
        XCTAssertEqual(updated.status, .approved)

        // A second request, declined with a reason.
        try await client.requestMoney(amount: .eur(1_000), purpose: .other, recipientID: recipients[1].id, key: "k")
        // Requests I sent don't show up in *my* pending list — only ones asked of me.
        after = try await client.pendingRequests()
        XCTAssertTrue(after.isEmpty)
    }

    func testDeclineReasonIsRecorded() async throws {
        let client = StubChatPayClient(recipients: recipients)
        let pending = try await client.pendingRequests()
        let request = pending[0].request
        try await client.respond(to: request.id, recipientID: recipients[0].id, approve: false, reason: "Not right now")
        let thread = try await client.thread(for: recipients[0].id)
        guard case .moneyRequest(let updated) = thread.messages.first else { return XCTFail() }
        XCTAssertEqual(updated.status, .declined(reason: "Not right now"))
    }

    func testRetryingARequestWithTheSameKeyNeverDuplicates() async throws {
        let client = StubChatPayClient(recipients: recipients, seedDemoRequest: false)
        try await client.requestMoney(amount: .eur(2_000), purpose: .gift, recipientID: recipients[0].id, key: "same")
        try await client.requestMoney(amount: .eur(2_000), purpose: .gift, recipientID: recipients[0].id, key: "same")
        let thread = try await client.thread(for: recipients[0].id)
        XCTAssertEqual(thread.messages.count, 1)
    }
}
