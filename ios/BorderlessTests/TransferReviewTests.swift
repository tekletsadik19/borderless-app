import BorderlessNetworking
import XCTest
@testable import Borderless

@MainActor
final class TransferReviewTests: XCTestCase {
    private let mom = Recipient(id: "r", rail: .telebirr, accountReference: "911223344", displayName: "Mom", resolvedName: "Tigist Alemu")
    private let locale = Locale(identifier: "en_US")

    private func quote(_ send: Money) -> Quote {
        let (fee, receive) = StubQuotesClient.compute(send: send)
        return Quote(id: "q", send: send, fee: fee, rate: 165, receive: receive, validFor: .seconds(900), isLocked: true)
    }

    private func client() -> StubTransfersClient { StubTransfersClient(step: .milliseconds(5), holdDuration: .milliseconds(20)) }

    private func create(_ client: StubTransfersClient, euros: Int64) async throws -> Transfer {
        try await client.create(idempotencyKey: UUID().uuidString, quote: quote(.eur(euros * 100)), recipient: mom, purpose: .family, payIn: .bank)
    }

    /// Reads updates until `stop` is true for one, or the stream ends.
    private func collect(_ client: StubTransfersClient, _ transfer: Transfer, until stop: @escaping @Sendable (Transfer) -> Bool = { _ in false }) async -> [Transfer] {
        var seen: [Transfer] = []
        for await update in client.updates(for: transfer) {
            seen.append(update)
            if stop(update) { break }
        }
        return seen
    }

    // MARK: stub scenarios

    func testSmallTransfersPassAnAutomaticCheckWithNoQuestions() async throws {
        let c = client()
        let seen = await collect(c, try await create(c, euros: 200))
        let review = seen.first { $0.status == .complianceReview }?.review
        XCTAssertEqual(review?.stage, .checking)
        XCTAssertEqual(seen.last?.status, .completed)
        XCTAssertTrue(seen.filter { $0.status != .complianceReview }.allSatisfy { $0.review == nil }, "the review only lives while checking")
    }

    func testALargerTransferAsksForSourceOfFundsAndWaitsForTheAnswer() async throws {
        let c = client()
        let transfer = try await create(c, euros: 1_500)
        let stream = Task { await self.collect(c, transfer) }
        try await Task.sleep(for: .milliseconds(300))
        // Still waiting on the sender, nothing past the review has happened.
        let response = ReviewResponse(sourceOfFunds: .salary, note: "  March salary  ")
        let asked = transfer.with(status: .complianceReview)
        let updated = try await c.respond(to: asked, with: response)
        XCTAssertEqual(updated.review?.stage, .reviewing)
        let seen = await stream.value
        let stages = seen.compactMap { $0.review?.stage }
        XCTAssertEqual(stages.first, .needsInformation(.sourceOfFunds))
        XCTAssertTrue(stages.contains(.reviewing))
        XCTAssertEqual(seen.last?.status, .completed)
        let waitingOnSender = seen.first { $0.review?.needsSender == true }
        XCTAssertNotNil(waitingOnSender)
        XCTAssertEqual(response.note, "March salary", "the note is trimmed")
    }

    func testTheSenderIsNotAskedTwiceAndCannotAnswerWhenNothingIsAsked() async throws {
        let c = client()
        let small = try await create(c, euros: 50)
        do { _ = try await c.respond(to: small, with: ReviewResponse(sourceOfFunds: .savings)); XCTFail("nothing to answer") } catch {
            XCTAssertEqual(error as? TransferError, .notWaiting)
        }
    }

    func testVeryLargeTransfersEndInAFullRefundAfterTheReview() async throws {
        let c = client()
        let transfer = try await create(c, euros: 3_500)
        let stream = Task { await self.collect(c, transfer) }
        try await Task.sleep(for: .milliseconds(200))
        _ = try await c.respond(to: transfer.with(status: .complianceReview), with: ReviewResponse(sourceOfFunds: .gift))
        let seen = await stream.value
        XCTAssertEqual(seen.last?.status, .refunded)
        XCTAssertFalse(seen.contains { $0.status == .payoutPending }, "never paid out")
    }

    func testCancellingWhileWeWaitOnTheSenderEndsCancelled() async throws {
        let c = client()
        let transfer = try await create(c, euros: 1_500)
        let stream = Task { await self.collect(c, transfer) }
        try await Task.sleep(for: .milliseconds(200))
        let cancelled = try await c.cancel(transfer.with(status: .complianceReview))
        XCTAssertEqual(cancelled.status, .cancelled)
        XCTAssertNil(cancelled.review)
        let seen = await stream.value
        XCTAssertEqual(seen.last?.status, .cancelled)
    }

    // MARK: presentation

    func testTimelineSentencesReadSensiblyForEachStage() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        func review(_ stage: TransferReview.Stage) -> TransferReview { TransferReview(stage: stage, expectedBy: now.addingTimeInterval(86_400), updatedAt: now) }
        XCTAssertEqual(ReviewPresentation.timeline(for: review(.checking), now: now, locale: locale), "Usually a few minutes.")
        XCTAssertTrue(ReviewPresentation.timeline(for: review(.needsInformation(.sourceOfFunds)), now: now, locale: locale).contains("within a day"))
        let reviewing = ReviewPresentation.timeline(for: review(.reviewing), now: now, locale: locale)
        XCTAssertTrue(reviewing.contains("usually sooner"), reviewing)
        XCTAssertTrue(reviewing.contains("Jan") || reviewing.contains("Feb"), "names the day it expects to finish by: \(reviewing)")
    }

    func testUpdatedTimeIsRelativeAndSaysJustNowForFreshChanges() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let fresh = TransferReview(stage: .checking, expectedBy: now, updatedAt: now.addingTimeInterval(-20))
        let older = TransferReview(stage: .checking, expectedBy: now, updatedAt: now.addingTimeInterval(-600))
        XCTAssertEqual(ReviewPresentation.updated(fresh, now: now, locale: locale), "Updated just now")
        XCTAssertTrue(ReviewPresentation.updated(older, now: now, locale: locale).contains("10 minutes ago"))
    }

    func testOnlyTheNeedsInformationStageWaitsOnTheSender() {
        let now = Date()
        XCTAssertTrue(TransferReview(stage: .needsInformation(.sourceOfFunds), expectedBy: now, updatedAt: now).needsSender)
        XCTAssertFalse(TransferReview(stage: .checking, expectedBy: now, updatedAt: now).needsSender)
        XCTAssertFalse(TransferReview(stage: .reviewing, expectedBy: now, updatedAt: now).needsSender)
    }

    func testTheNoteIsClampedAndPassedThrough() {
        let long = String(repeating: "a", count: 500)
        XCTAssertEqual(ReviewResponse(sourceOfFunds: .other, note: long).note.count, ReviewResponse.maximumNoteLength)
    }

    // MARK: copy guard

    /// Telling a customer their payment was held for suspicion, a report or an
    /// investigation can be a criminal offence ("tipping off"). Review copy
    /// may say what we need, how long, and that money is safe. Never why.
    func testReviewCopyNeverSaysWhyATransferIsHeld() throws {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Borderless/Features/Review")
        let files = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil).filter { $0.pathExtension == "swift" }
        XCTAssertFalse(files.isEmpty, "review views not found at \(folder.path)")
        let banned = ["suspicious", "suspect", "launder", "investigat", "fraud", "criminal", "illegal", "unusual activity", "\\baml\\b", "\\bsar\\b", "reported to"]
        let literal = try NSRegularExpression(pattern: #""(?:[^"\\]|\\.)*""#)
        for file in files {
            let source = try String(contentsOf: file, encoding: .utf8)
            for line in source.split(separator: "\n", omittingEmptySubsequences: false) where !line.trimmingCharacters(in: .whitespaces).hasPrefix("//") {
                let text = String(line)
                for match in literal.matches(in: text, range: NSRange(text.startIndex..., in: text)) {
                    let string = (text as NSString).substring(with: match.range).lowercased()
                    for pattern in banned where string.range(of: pattern, options: .regularExpression) != nil {
                        XCTFail("\(file.lastPathComponent): copy \(string) uses \"\(pattern)\", which could tip a customer off")
                    }
                }
            }
        }
    }

    // MARK: view model

    func testSubmittingAReviewAnswerUpdatesTheTransferEverywhere() async throws {
        let c = client()
        let deps = SendDependencies(quotes: StubQuotesClient(latency: .zero), recipients: StubRecipientsClient(latency: .zero), transfers: c, wallet: StubWalletClient(seed: []))
        let model = SendViewModel(deps: deps)
        let transfer = try await create(c, euros: 1_500)
        let waiting = Task { await self.collect(c, transfer) }
        try await Task.sleep(for: .milliseconds(200))
        let ok = await model.submitReview(transfer.with(status: .complianceReview), ReviewResponse(sourceOfFunds: .business))
        XCTAssertTrue(ok)
        XCTAssertEqual(model.transfers.first?.review?.stage, .reviewing)
        waiting.cancel()
        let notWaiting = await model.submitReview(transfer.with(status: .complianceReview), ReviewResponse(sourceOfFunds: .business))
        XCTAssertFalse(notWaiting, "a second answer is refused")
    }
}
