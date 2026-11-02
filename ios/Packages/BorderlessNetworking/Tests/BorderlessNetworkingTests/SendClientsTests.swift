import XCTest
@testable import BorderlessNetworking

final class SendClientsTests: XCTestCase {
    func testQuoteMatchesBackendArithmetic() async throws {
        // Backend: fee = round(20000 * 0.015) = 300; receive = round(19700 * 165) = 3_250_500
        let quote = try await StubQuotesClient(latency: .zero).getQuote(send: .eur(20_000))
        XCTAssertEqual(quote.fee, .eur(300))
        XCTAssertEqual(quote.receive, .etb(3_250_500))
        XCTAssertEqual(quote.rate, 165.0)
        XCTAssertFalse(quote.isLocked)
    }

    func testFeeIsTakenBeforeConversionAndRoundsHalfAwayFromZero() {
        // 333 * 0.015 = 4.995 -> 5; (333 - 5) * 165 = 54120
        let (fee, receive) = StubQuotesClient.compute(send: .eur(333))
        XCTAssertEqual(fee, .eur(5))
        XCTAssertEqual(receive, .etb(54_120))
    }

    func testTooSmallAmountIsRefused() async {
        do {
            _ = try await StubQuotesClient(latency: .zero).getQuote(send: .eur(499))
            XCTFail("below the minimum must fail")
        } catch { XCTAssertEqual(error as? QuoteError, .amountTooSmall) }
    }

    func testLockingKeepsTheSameFiguresAndUnknownQuotesAreExpired() async throws {
        let client = StubQuotesClient(latency: .zero)
        let quote = try await client.getQuote(send: .eur(10_000))
        let locked = try await client.lockRate(quoteID: quote.id)
        XCTAssertTrue(locked.isLocked)
        XCTAssertEqual(locked.receive, quote.receive)
        XCTAssertEqual(locked.validFor, .seconds(900))
        do {
            _ = try await client.lockRate(quoteID: "nope")
            XCTFail("unknown quote must be expired")
        } catch { XCTAssertEqual(error as? QuoteError, .expired) }
    }

    func testRecipientNameMustBeConfirmedAndUnknownAccountsAreNotFound() async throws {
        let client = StubRecipientsClient(latency: .zero)
        let name = try await client.checkName(rail: .telebirr, accountReference: "0911223344")
        XCTAssertNotNil(name)
        let unknown = try await client.checkName(rail: .telebirr, accountReference: "0911223300")
        XCTAssertNil(unknown)
        do {
            _ = try await client.add(rail: .telebirr, accountReference: "0911223344", displayName: "Mom", confirmedResolvedName: "Somebody Else")
            XCTFail("a mismatched name must be refused")
        } catch { XCTAssertEqual(error as? RecipientError, .nameMismatch) }
        let added = try await client.add(rail: .telebirr, accountReference: "0911223344", displayName: "Mom", confirmedResolvedName: name!)
        let all = try await client.list()
        XCTAssertEqual(all, [added])
    }

    func testCreateTransferIsIdempotentAndNeedsALockedQuote() async throws {
        let quotes = StubQuotesClient(latency: .zero)
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .telebirr, accountReference: "0911223344", displayName: "Mom", resolvedName: "Abebe Kebede")
        let unlocked = try await quotes.getQuote(send: .eur(20_000))
        do {
            _ = try await transfers.create(idempotencyKey: "k", quote: unlocked, recipient: recipient, purpose: .family, payIn: .bank)
            XCTFail("an unlocked quote must be refused")
        } catch { XCTAssertEqual(error as? TransferError, .quoteExpired) }
        let locked = try await quotes.lockRate(quoteID: unlocked.id)
        let first = try await transfers.create(idempotencyKey: "k", quote: locked, recipient: recipient, purpose: .family, payIn: .bank)
        let retry = try await transfers.create(idempotencyKey: "k", quote: locked, recipient: recipient, purpose: .family, payIn: .bank)
        XCTAssertEqual(first.id, retry.id)
    }

    func testTransferWalksTheTimelineToDelivered() async throws {
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .mpesa, accountReference: "0911223344", displayName: "Mom", resolvedName: "X")
        let quote = Quote(id: "q", send: .eur(20_000), fee: .eur(300), rate: 165, receive: .etb(3_250_500), validFor: .seconds(900), isLocked: true)
        let transfer = try await transfers.create(idempotencyKey: "a", quote: quote, recipient: recipient, purpose: .family, payIn: .bank)
        var seen: [TransferStatus] = []
        for await update in transfers.updates(for: transfer) { seen.append(update.status) }
        XCTAssertEqual(seen, [.complianceReview, .payInPending, .payInSettled, .payoutPending, .completed])
    }

    func testFailingPayoutEndsRefunded() async throws {
        let transfers = StubTransfersClient(step: .zero, holdDuration: .zero)
        let recipient = Recipient(id: "r", rail: .telebirr, accountReference: "0911223999", displayName: "Mom", resolvedName: "X")
        let quote = Quote(id: "q", send: .eur(5_000), fee: .eur(75), rate: 165, receive: .etb(812_625), validFor: .seconds(900), isLocked: true)
        let transfer = try await transfers.create(idempotencyKey: "b", quote: quote, recipient: recipient, purpose: .family, payIn: .bank)
        var last: TransferStatus?
        for await update in transfers.updates(for: transfer) { last = update.status }
        XCTAssertEqual(last, .refunded)
    }
}

final class OnboardingClientsTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_790_000_000) // 2026-09-21

    private func details(day: Int, month: Int, year: Int) -> PersonalDetails {
        PersonalDetails(firstName: "Selam", lastName: "Tesfaye", birthDay: day, birthMonth: month, birthYear: year, countryCode: "NL")
    }

    func testImpossibleCalendarDatesAreRejected() {
        XCTAssertNil(details(day: 31, month: 2, year: 1990).birthDate())
        XCTAssertNil(details(day: 0, month: 5, year: 1990).birthDate())
        XCTAssertNil(details(day: 15, month: 13, year: 1990).birthDate())
        XCTAssertNotNil(details(day: 29, month: 2, year: 2000).birthDate())
        XCTAssertNil(details(day: 29, month: 2, year: 2001).birthDate())
    }

    func testAgeGate() {
        XCTAssertTrue(details(day: 1, month: 1, year: 1990).isAdult(on: now))
        XCTAssertFalse(details(day: 1, month: 1, year: 2015).isAdult(on: now), "a child cannot open an account")
        XCTAssertFalse(details(day: 1, month: 1, year: 1890).isAdult(on: now), "implausibly old is a typo")
        XCTAssertFalse(details(day: 1, month: 1, year: 2090).isAdult(on: now), "a birth date in the future is invalid")
    }

    func testTurningEighteenTodayCounts() {
        let cal = Calendar(identifier: .gregorian)
        let today = cal.dateComponents([.year, .month, .day], from: now)
        XCTAssertTrue(details(day: today.day!, month: today.month!, year: today.year! - 18).isAdult(on: now))
        XCTAssertFalse(details(day: today.day!, month: today.month!, year: today.year! - 17).isAdult(on: now))
    }

    func testAppleSignInAndPasscodeReset() async throws {
        let client = StubIdentityClient(latency: .zero)
        let first = try await client.verifyApple(identityToken: "apple-user-1", nonce: "n")
        XCTAssertTrue(first.isNewUser)
        _ = try await client.setPIN(preAuthToken: first.preAuthToken, pin: "482915", language: .english)

        let again = try await client.verifyApple(identityToken: "apple-user-1", nonce: "n")
        XCTAssertFalse(again.isNewUser)
        do {
            _ = try await client.resetPIN(preAuthToken: again.preAuthToken, newPIN: "123456")
            XCTFail("weak PIN")
        } catch { XCTAssertEqual(error as? IdentityError, .weakPIN) }
        _ = try await client.resetPIN(preAuthToken: again.preAuthToken, newPIN: "907153")

        let third = try await client.verifyApple(identityToken: "apple-user-1", nonce: "n")
        do {
            _ = try await client.loginPIN(preAuthToken: third.preAuthToken, pin: "482915")
            XCTFail("old PIN must not work after a reset")
        } catch { XCTAssertEqual(error as? IdentityError, .wrongPIN) }
        _ = try await client.loginPIN(preAuthToken: third.preAuthToken, pin: "907153")

        do {
            _ = try await client.verifyApple(identityToken: "", nonce: "n")
            XCTFail("empty token")
        } catch { XCTAssertEqual(error as? IdentityError, .invalidCode) }
    }

    func testKycNeedsBothPhotosAndScenariosFollowTheName() async throws {
        let kyc = StubKycClient(latency: .zero)
        let session = try await kyc.start(document: .passport, applicant: details(day: 1, month: 1, year: 1990))
        do {
            _ = try await kyc.submit(sessionID: session)
            XCTFail("must not decide without photos")
        } catch { XCTAssertEqual(error as? KycError, .invalidSession) }
        try await kyc.upload(sessionID: session, photo: .documentFront, jpeg: Data([1]))
        try await kyc.upload(sessionID: session, photo: .selfie, jpeg: Data([2]))
        let approved = try await kyc.submit(sessionID: session)
        XCTAssertEqual(approved, .approved)

        var reviewed = details(day: 1, month: 1, year: 1990)
        reviewed.lastName = "Review"
        let s2 = try await kyc.start(document: .idCard, applicant: reviewed)
        try await kyc.upload(sessionID: s2, photo: .documentFront, jpeg: Data([1]))
        try await kyc.upload(sessionID: s2, photo: .selfie, jpeg: Data([2]))
        let review = try await kyc.submit(sessionID: s2)
        XCTAssertEqual(review, .needsReview)
    }
}
