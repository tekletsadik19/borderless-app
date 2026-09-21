import BorderlessNetworking
import XCTest
@testable import Borderless

final class SendReducerTests: XCTestCase {
    private let mom = Recipient(id: "r1", rail: .telebirr, accountReference: "0911223344", displayName: "Mom", resolvedName: "Abebe Kebede")

    private func reduce(_ state: inout SendState, _ actions: SendAction...) -> SendEffect? {
        var last: SendEffect?
        for action in actions { last = SendState.reduce(&state, action, newKey: { "key-1" }) }
        return last
    }

    private func type(_ text: String, into state: inout SendState) {
        for character in text {
            if character == "." { _ = reduce(&state, .amountDecimal) } else if let digit = character.wholeNumberValue { _ = reduce(&state, .amountDigit(digit)) }
        }
    }

    private func quote(_ send: Money, locked: Bool = false) -> Quote {
        let (fee, receive) = StubQuotesClient.compute(send: send)
        return Quote(id: "q1", send: send, fee: fee, rate: 165, receive: receive, validFor: locked ? .seconds(900) : .seconds(60), isLocked: locked)
    }

    // MARK: preferred recipient

    func testContinuingWithAPreferredRecipientLocksTheRateWithoutPickingAgain() {
        var state = SendState()
        _ = reduce(&state, .preferRecipient(mom))
        type("200", into: &state)
        _ = reduce(&state, .quoteLoaded(.success(quote(.eur(20_000))), seq: state.quoteSeq))
        let effect = reduce(&state, .continueFromAmount)
        XCTAssertEqual(effect, .lockRate(quoteID: "q1"))
        XCTAssertEqual(state.selected, mom)
    }

    func testPreferringARecipientIsIgnoredOnceThePickerIsOpen() {
        var state = SendState()
        state.step = .recipients
        _ = reduce(&state, .preferRecipient(mom))
        XCTAssertNil(state.preferred)
    }

    // MARK: sending from another currency

    func testPickingAnotherCurrencyRequotesTheTypedAmountInIt() {
        var state = SendState()
        state.balances = [Balance(currency: .usd, minorUnits: 50_000)]
        type("100", into: &state)
        XCTAssertEqual(reduce(&state, .sourceSelected(.usd)), .fetchQuote(.init(minorUnits: 10_000, currency: "USD"), seq: state.quoteSeq))
        XCTAssertNil(state.quote)
    }

    func testMinimumScalesWithTheCurrency() {
        var state = SendState()
        _ = reduce(&state, .sourceSelected(.sek))
        type("40", into: &state)
        XCTAssertEqual(state.failure, .amountTooSmall)
        type("0", into: &state)
        XCTAssertNil(state.failure)
    }

    func testNonEuroCurrenciesNeedEnoughBalanceButEuroFallsBackToTheBank() {
        var state = SendState()
        state.balances = [Balance(currency: .usd, minorUnits: 5_000)]
        _ = reduce(&state, .sourceSelected(.usd))
        type("100", into: &state)
        _ = reduce(&state, .quoteLoaded(.success(quote(.init(minorUnits: 10_000, currency: "USD"))), seq: state.quoteSeq))
        XCTAssertFalse(state.canFund)
        XCTAssertFalse(state.canContinueFromAmount)
        state.balances = [Balance(currency: .usd, minorUnits: 20_000)]
        XCTAssertTrue(state.paysFromBalance)
        XCTAssertTrue(state.canContinueFromAmount)

        var euro = SendState()
        type("100", into: &euro)
        XCTAssertTrue(euro.canFund)
        XCTAssertFalse(euro.paysFromBalance)
    }

    // MARK: amount

    func testTypingBuildsAnAmountAndRequestsAQuote() {
        var state = SendState()
        type("200", into: &state)
        XCTAssertEqual(state.amountText, "200")
        XCTAssertEqual(state.sendAmount, .eur(20_000))
        XCTAssertEqual(reduce(&state, .amountDigit(0)), .fetchQuote(.eur(200_000), seq: state.quoteSeq))
    }

    func testDecimalsAreLimitedToTwoPlacesAndOnePoint() {
        var state = SendState()
        type("12.345.6", into: &state)
        XCTAssertEqual(state.amountText, "12.34")
        XCTAssertEqual(state.sendAmount, .eur(1_234))
    }

    func testLeadingDecimalAndLeadingZeroBehaveLikeABankingApp() {
        var state = SendState()
        _ = reduce(&state, .amountDecimal)
        XCTAssertEqual(state.amountText, "0.")
        state = SendState()
        type("05", into: &state)
        XCTAssertEqual(state.amountText, "5")
    }

    func testIntegerDigitsAreCapped() {
        var state = SendState()
        type("1234567", into: &state)
        XCTAssertEqual(state.amountText, "12345")
    }

    func testBelowTheMinimumShowsAnErrorAndAsksForNoQuote() {
        var state = SendState()
        XCTAssertNil(reduce(&state, .amountDigit(4)))
        XCTAssertEqual(state.failure, .amountTooSmall)
        XCTAssertNil(state.quote)
        XCTAssertFalse(state.canContinueFromAmount)
    }

    func testStaleQuoteResponsesAreIgnored() {
        var state = SendState()
        type("20", into: &state)
        let staleSeq = state.quoteSeq
        _ = reduce(&state, .amountDigit(0))
        _ = reduce(&state, .quoteLoaded(.success(quote(.eur(2_000))), seq: staleSeq))
        XCTAssertNil(state.quote, "a response for an older amount must not overwrite the newer one")
        _ = reduce(&state, .quoteLoaded(.success(quote(.eur(20_000))), seq: state.quoteSeq))
        XCTAssertEqual(state.quote?.send, .eur(20_000))
        XCTAssertTrue(state.canContinueFromAmount)
    }

    func testCannotContinueWhileTheQuoteIsForADifferentAmount() {
        var state = SendState()
        type("20", into: &state)
        _ = reduce(&state, .quoteLoaded(.success(quote(.eur(2_000))), seq: state.quoteSeq))
        XCTAssertTrue(state.canContinueFromAmount)
        _ = reduce(&state, .amountDigit(5))
        XCTAssertFalse(state.canContinueFromAmount, "amount changed, quote is stale")
    }

    func testDeleteRemovesTheLastCharacter() {
        var state = SendState()
        type("12.5", into: &state)
        _ = reduce(&state, .amountDelete, .amountDelete)
        XCTAssertEqual(state.amountText, "12")
    }

    // MARK: recipients

    private func onRecipients() -> SendState {
        var state = SendState()
        type("200", into: &state)
        _ = reduce(&state, .quoteLoaded(.success(quote(.eur(20_000))), seq: state.quoteSeq))
        return state
    }

    func testContinueLoadsRecipientsOnlyOnce() {
        var state = onRecipients()
        XCTAssertEqual(reduce(&state, .continueFromAmount), .loadRecipients)
        _ = reduce(&state, .recipientsLoaded(.success([mom])), .back)
        XCTAssertNil(reduce(&state, .continueFromAmount), "already loaded")
        XCTAssertEqual(state.step, .recipients)
    }

    func testSelectingARecipientLocksTheRateAndCreatesAnIdempotencyKey() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .recipientsLoaded(.success([mom])))
        XCTAssertEqual(reduce(&state, .selectRecipient(mom)), .lockRate(quoteID: "q1"))
        XCTAssertEqual(state.idempotencyKey, "key-1")
        XCTAssertTrue(state.isBusy)
        _ = reduce(&state, .rateLocked(.success(quote(.eur(20_000), locked: true)), at: Date(timeIntervalSince1970: 100)))
        XCTAssertEqual(state.step, .details)
        XCTAssertEqual(state.lockRemaining(now: Date(timeIntervalSince1970: 400)), .seconds(600))
        XCTAssertEqual(state.lockRemaining(now: Date(timeIntervalSince1970: 5_000)), .zero)
    }

    func testExpiredLockSendsTheUserBackWithAFreshQuoteRequest() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .recipientsLoaded(.success([mom])), .selectRecipient(mom))
        let effect = reduce(&state, .rateLocked(.failure(.expired), at: Date()))
        XCTAssertEqual(state.step, .amount)
        XCTAssertEqual(state.failure, .quoteExpired)
        XCTAssertEqual(effect, .fetchQuote(.eur(20_000), seq: state.quoteSeq))
    }

    // MARK: add recipient

    func testNameIsCheckedOnceTheAccountNumberIsLongEnough() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .addRecipientTapped)
        XCTAssertNil(reduce(&state, .referenceChanged("09112233")))
        XCTAssertEqual(reduce(&state, .referenceChanged("0911223344")), .checkName(.telebirr, reference: "0911223344"))
        XCTAssertEqual(state.draft.nameCheck, .checking)
    }

    func testStaleNameCheckResultsAreIgnored() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .addRecipientTapped, .referenceChanged("0911223344"), .referenceChanged("0911223355"))
        _ = reduce(&state, .nameChecked(.success("Old Person"), reference: "0911223344"))
        XCTAssertEqual(state.draft.nameCheck, .checking)
    }

    func testUnknownAccountShowsNotFoundAndCannotBeSaved() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .addRecipientTapped, .referenceChanged("0911223300"))
        _ = reduce(&state, .nameChecked(.success(nil), reference: "0911223300"), .displayNameChanged("Mom"))
        XCTAssertEqual(state.failure, .nameNotFound)
        XCTAssertNil(reduce(&state, .saveRecipient))
    }

    func testSavingRequiresAConfirmedNameAndAFriendlyName() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .addRecipientTapped, .referenceChanged("0911223344"))
        _ = reduce(&state, .nameChecked(.success("Abebe Kebede"), reference: "0911223344"))
        XCTAssertNil(reduce(&state, .saveRecipient), "needs a display name")
        _ = reduce(&state, .displayNameChanged("  Mom "))
        XCTAssertEqual(
            reduce(&state, .saveRecipient),
            .addRecipient(.telebirr, reference: "0911223344", displayName: "Mom", resolvedName: "Abebe Kebede")
        )
    }

    func testChangingTheRailClearsAConfirmedName() {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .addRecipientTapped, .referenceChanged("0911223344"))
        _ = reduce(&state, .nameChecked(.success("Abebe Kebede"), reference: "0911223344"))
        _ = reduce(&state, .railSelected(.mpesa))
        XCTAssertNotEqual(state.draft.nameCheck, .found("Abebe Kebede"))
    }

    // MARK: send and track

    private func onReview() -> SendState {
        var state = onRecipients()
        _ = reduce(&state, .continueFromAmount, .recipientsLoaded(.success([mom])), .selectRecipient(mom))
        _ = reduce(&state, .rateLocked(.success(quote(.eur(20_000), locked: true)), at: Date()))
        state.sentBefore = ["Mom"]
        _ = reduce(&state, .purposeSelected(.family), .continueFromDetails)
        return state
    }

    func testConfirmingCreatesTheTransferWithTheSameKeyEveryTime() {
        var state = onReview()
        let locked = state.lockedQuote!
        XCTAssertEqual(reduce(&state, .confirmSend), .createTransfer(key: "key-1", quote: locked, recipient: mom, purpose: .family, payIn: .bank))
        XCTAssertNil(reduce(&state, .confirmSend), "a second tap while busy does nothing (no double send)")
        _ = reduce(&state, .transferCreated(.failure(.network)))
        XCTAssertEqual(reduce(&state, .confirmSend), .createTransfer(key: "key-1", quote: locked, recipient: mom, purpose: .family, payIn: .bank), "retry reuses the key")
    }

    func testTransferUpdatesFlowIntoTheTracker() {
        var state = onReview()
        _ = reduce(&state, .confirmSend)
        let created = Transfer(id: "t1", status: .quoteReserved, send: .eur(20_000), receive: .etb(3_250_500), recipientName: "Mom", createdAt: Date())
        XCTAssertEqual(reduce(&state, .transferCreated(.success(created))), .track(created))
        XCTAssertEqual(state.step, .tracking)
        _ = reduce(&state, .transferUpdated(created.with(status: .completed)))
        XCTAssertEqual(state.transfer?.status, .completed)
        _ = reduce(&state, .transferUpdated(Transfer(id: "other", status: .failed, send: .eur(1), receive: .etb(1), recipientName: "x", createdAt: Date())))
        XCTAssertEqual(state.transfer?.status, .completed, "updates for another transfer are ignored")
    }

    func testBackFromReviewReturnsToDetailsAndFromDetailsToRecipientsDroppingTheLock() {
        var state = onReview()
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .details)
        XCTAssertNotNil(state.lockedQuote)
        _ = reduce(&state, .back)
        XCTAssertEqual(state.step, .recipients)
        XCTAssertNil(state.lockedQuote)
    }

    // MARK: details, safety, cancel

    private func onDetails(amount: Int64 = 20_000, sentBefore: Set<String> = ["Mom"]) -> SendState {
        var state = onRecipients()
        state.sentBefore = sentBefore
        _ = reduce(&state, .continueFromAmount, .recipientsLoaded(.success([mom])), .selectRecipient(mom))
        _ = reduce(&state, .rateLocked(.success(quote(.eur(amount), locked: true)), at: Date()))
        return state
    }

    func testContinuingNeedsAPurposeAndPayInDefaultsSensibly() {
        var state = onDetails()
        XCTAssertNil(reduce(&state, .continueFromDetails))
        XCTAssertEqual(state.step, .details, "no purpose yet")
        XCTAssertEqual(state.effectivePayIn, .bank, "EUR without a balance is paid by bank")
        _ = reduce(&state, .purposeSelected(.education), .continueFromDetails)
        XCTAssertEqual(state.step, .review)
        XCTAssertEqual(state.purpose, .education)
    }

    func testABalanceThatCoversTheAmountBecomesTheDefaultAndCardAddsItsFee() {
        var state = onDetails()
        state.balances = [Balance(currency: .eur, minorUnits: 50_000)]
        XCTAssertEqual(state.availablePayIns, [.wallet, .bank, .card])
        XCTAssertEqual(state.effectivePayIn, .wallet)
        _ = reduce(&state, .payInSelected(.card))
        XCTAssertEqual(state.payInFee, .eur(200), "1% of EUR 200 on top")
        _ = reduce(&state, .payInSelected(.bank))
        XCTAssertNil(state.payInFee)
    }

    func testOtherCurrenciesCanOnlyBePaidFromTheirBalance() {
        var state = SendState()
        state.currency = .usd
        state.balances = [Balance(currency: .usd, minorUnits: 100_000)]
        _ = reduce(&state, .amountDigit(5), .amountDigit(0))
        XCTAssertEqual(state.availablePayIns, [.wallet], "no bank or card for USD")
        _ = reduce(&state, .amountDigit(0), .amountDigit(0), .amountDigit(0))
        XCTAssertEqual(state.availablePayIns, [], "USD 50,000 is more than the balance, so there is no way to pay")
    }

    func testAFirstTransferToSomeoneNeedsAnAcknowledgementBeforeSending() {
        var state = onDetails(sentBefore: [])
        _ = reduce(&state, .purposeSelected(.gift), .continueFromDetails)
        XCTAssertEqual(state.riskReasons, [.firstTime])
        XCTAssertFalse(state.canConfirm)
        XCTAssertNil(reduce(&state, .confirmSend), "blocked until the sender confirms they know them")
        _ = reduce(&state, .acknowledgeRisk(true))
        XCTAssertTrue(state.canConfirm)
        XCTAssertNotNil(reduce(&state, .confirmSend))
    }

    func testALargeTransferIsFlaggedEvenForSomeoneKnown() {
        var state = onDetails(amount: 150_000)
        _ = reduce(&state, .purposeSelected(.housing), .continueFromDetails)
        XCTAssertEqual(state.riskReasons, [.large])
        XCTAssertFalse(state.canConfirm)
    }

    func testAKnownRecipientAndNormalAmountNeedsNoTick() {
        var state = onDetails()
        _ = reduce(&state, .purposeSelected(.family), .continueFromDetails)
        XCTAssertEqual(state.riskReasons, [])
        XCTAssertTrue(state.canConfirm)
    }

    func testGoingBackClearsTheAcknowledgement() {
        var state = onDetails(sentBefore: [])
        _ = reduce(&state, .purposeSelected(.gift), .continueFromDetails, .acknowledgeRisk(true), .back)
        XCTAssertFalse(state.acknowledgedRisk)
    }

    func testCancellingIsOnlyOfferedBeforePayout() {
        var state = onReview()
        _ = reduce(&state, .confirmSend)
        let created = Transfer(id: "t1", status: .payInPending, send: .eur(20_000), receive: .etb(3_250_500), recipientName: "Mom", createdAt: Date(), purpose: .family, payIn: .bank)
        _ = reduce(&state, .transferCreated(.success(created)))
        XCTAssertEqual(reduce(&state, .cancelTransfer), .cancel(created))
        XCTAssertTrue(state.isBusy)
        _ = reduce(&state, .transferCancelled(.success(created.with(status: .cancelled))))
        XCTAssertEqual(state.transfer?.status, .cancelled)
        XCTAssertFalse(state.isBusy)

        _ = reduce(&state, .transferUpdated(created.with(status: .payoutPending)))
        XCTAssertNil(reduce(&state, .cancelTransfer), "cancelled is terminal")
    }

    func testTooLateToCancelExplainsWhy() {
        var state = onReview()
        _ = reduce(&state, .confirmSend)
        let created = Transfer(id: "t1", status: .payInSettled, send: .eur(20_000), receive: .etb(3_250_500), recipientName: "Mom", createdAt: Date())
        _ = reduce(&state, .transferCreated(.success(created)), .cancelTransfer)
        _ = reduce(&state, .transferCancelled(.failure(.tooLate)))
        XCTAssertEqual(state.failure, .cancelTooLate)
        XCTAssertFalse(state.isBusy)
    }

    func testCompletedTransfersMakeARecipientKnown() {
        var state = onReview()
        _ = reduce(&state, .confirmSend)
        let created = Transfer(id: "t1", status: .quoteReserved, send: .eur(20_000), receive: .etb(3_250_500), recipientName: "Hana", createdAt: Date())
        _ = reduce(&state, .transferCreated(.success(created)))
        _ = reduce(&state, .transferUpdated(created.with(status: .completed)))
        XCTAssertTrue(state.sentBefore.contains("Hana"))
    }

    func testMoneyFormattingAndInitials() {
        XCTAssertEqual(Money.eur(20_000).formatted(in: Locale(identifier: "en_GB")), "€200.00")
        XCTAssertEqual(Money.etb(3_250_500).formatted(in: Locale(identifier: "en_GB")).replacingOccurrences(of: "\u{00A0}", with: " "), "ETB 32,505.00")
        XCTAssertEqual(mom.initials, "M")
        XCTAssertEqual(mom.maskedAccount, "telebirr •••3344")
        var state = SendState()
        type("1250.5", into: &state)
        XCTAssertEqual(state.displayAmount(locale: Locale(identifier: "en_GB")), "1,250.5")
    }
}
