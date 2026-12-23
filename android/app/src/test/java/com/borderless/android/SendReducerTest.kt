package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Quote
import com.borderless.android.send.Recipient
import com.borderless.android.send.SendAction
import com.borderless.android.send.SendEffect
import com.borderless.android.send.SendError
import com.borderless.android.send.SendException
import com.borderless.android.send.SendState
import com.borderless.android.send.SendStep
import com.borderless.android.send.Transfer
import com.borderless.android.send.TransferPurpose
import com.borderless.android.send.TransferStatus
import com.borderless.android.send.reduce
import java.math.BigDecimal
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SendReducerTest {
    private val abebe = Recipient("1", "Abebe Kebede", "ABEBE KEBEDE TESFAYE", PayoutRail.Telebirr, "0911223344")
    private fun quote(minor: Long, id: String = "q1") =
        Quote(id, Money.eur(minor), Money.eur(minor / 100), BigDecimal("165.00"), Money(minor * 160, "ETB"), 900)

    private fun typed(text: String, balance: Long = 500_000): SendState {
        var s = SendState(balanceMinor = balance)
        for (ch in text) s = reduce(s, if (ch == '.') SendAction.Decimal else SendAction.Digit(ch.digitToInt())).first
        return s
    }

    private fun withQuote(text: String, balance: Long = 500_000): SendState {
        val s = typed(text, balance)
        return reduce(s, SendAction.QuoteLoaded(Result.success(quote(s.sendMinor!!)), s.quoteSeq)).first
    }

    @Test fun `typing digits builds the amount and asks the server for a quote`() {
        var s = SendState(balanceMinor = 500_000)
        s = reduce(s, SendAction.Digit(1)).first
        val (next, effect) = reduce(s, SendAction.Digit(0))
        assertEquals("10", next.amountText)
        assertEquals(1000L, next.sendMinor)
        assertTrue(effect is SendEffect.FetchQuote)
        assertEquals(Money.eur(1000), (effect as SendEffect.FetchQuote).send)
    }

    @Test fun `amount is limited to two decimals and five integer digits`() {
        assertEquals("12.34", typed("12.345").amountText)
        assertEquals("12345", typed("123456").amountText)
    }

    @Test fun `a leading zero is replaced and a lone decimal starts at zero`() {
        assertEquals("5", typed("05").amountText)
        assertEquals("0.", typed(".").amountText)
    }

    @Test fun `below the minimum there is no quote request, only an error`() {
        val (s, effect) = reduce(SendState(balanceMinor = 500_000), SendAction.Digit(0))
        assertNull(effect)
        assertNull(s.sendMinor)
        val (small, e2) = reduce(typed("0."), SendAction.Digit(5))
        assertNull(e2)
        assertEquals(SendError.AmountTooSmall, small.error)
    }

    @Test fun `a stale quote response is ignored`() {
        val s = typed("10")
        val (after, _) = reduce(s, SendAction.QuoteLoaded(Result.success(quote(1000)), seq = s.quoteSeq - 1))
        assertNull(after.quote)
        assertTrue(after.isQuoting)
    }

    @Test fun `continue is blocked until the quote matches the typed amount and the balance covers it`() {
        assertFalse(typed("10").canContinueFromAmount)
        assertTrue(withQuote("10").canContinueFromAmount)
        assertFalse(withQuote("10", balance = 500).canContinueFromAmount)
        assertFalse(withQuote("10", balance = 0).canContinueFromAmount)
    }

    @Test fun `continue loads recipients once and then reuses them`() {
        val s = withQuote("10")
        val (loading, effect) = reduce(s, SendAction.ContinueFromAmount)
        assertEquals(SendStep.Recipients, loading.step)
        assertEquals(SendEffect.LoadRecipients, effect)
        val loaded = reduce(loading, SendAction.RecipientsLoaded(Result.success(listOf(abebe)))).first
        val back = reduce(loaded, SendAction.Back).first
        val (again, effect2) = reduce(back.copy(quote = s.quote), SendAction.ContinueFromAmount)
        assertEquals(SendStep.Recipients, again.step)
        assertNull(effect2)
    }

    @Test fun `a preferred recipient skips the list and locks the rate`() {
        val s = reduce(withQuote("10"), SendAction.Prefer(abebe)).first
        val (next, effect) = reduce(s, SendAction.ContinueFromAmount) { "key-1" }
        assertEquals(abebe, next.selected)
        assertEquals("key-1", next.idempotencyKey)
        assertEquals(SendEffect.LockRate("q1"), effect)
        assertTrue(next.isBusy)
    }

    @Test fun `an expired lock returns to the amount and fetches a fresh quote`() {
        var s = reduce(withQuote("10"), SendAction.ContinueFromAmount).first
        s = reduce(s, SendAction.RecipientsLoaded(Result.success(listOf(abebe)))).first
        s = reduce(s, SendAction.Select(abebe)) { "k" }.first
        val (next, effect) = reduce(s, SendAction.RateLocked(Result.failure(SendException(SendError.QuoteExpired)), 0))
        assertEquals(SendStep.Amount, next.step)
        assertEquals(SendError.QuoteExpired, next.error)
        assertTrue(effect is SendEffect.FetchQuote)
        assertNull(next.selected)
    }

    private fun atReview(amount: String, sentBefore: Set<String> = emptySet()): SendState {
        var s = reduce(withQuote(amount).copy(sentBefore = sentBefore), SendAction.ContinueFromAmount).first
        s = reduce(s, SendAction.RecipientsLoaded(Result.success(listOf(abebe)))).first
        s = reduce(s, SendAction.Select(abebe)) { "k" }.first
        return reduce(s, SendAction.RateLocked(Result.success(quote(s.sendMinor!!, "q-locked")), 1_000)).first
    }

    @Test fun `review needs a purpose, and a risky send also needs an acknowledgement`() {
        val safe = atReview("50", sentBefore = setOf("Abebe Kebede"))
        assertEquals(SendStep.Review, safe.step)
        assertFalse(safe.canConfirm)
        assertTrue(reduce(safe, SendAction.PurposeSelected(TransferPurpose.Family)).first.canConfirm)

        val first = reduce(atReview("50"), SendAction.PurposeSelected(TransferPurpose.Family)).first
        assertEquals(listOf(SendState.Risk.FirstTime), first.riskReasons)
        assertFalse(first.canConfirm)
        assertTrue(reduce(first, SendAction.AcknowledgeRisk(true)).first.canConfirm)

        val large = atReview("1000", sentBefore = setOf("Abebe Kebede"))
        assertEquals(listOf(SendState.Risk.Large), large.riskReasons)
    }

    @Test fun `confirm creates the transfer once with the idempotency key`() {
        val s = reduce(atReview("50", setOf("Abebe Kebede")), SendAction.PurposeSelected(TransferPurpose.Education)).first
        val (busy, effect) = reduce(s, SendAction.Confirm)
        assertTrue(busy.isBusy)
        val create = effect as SendEffect.Create
        assertEquals("k", create.key)
        assertEquals(TransferPurpose.Education, create.purpose)
        // A second tap while busy does nothing.
        assertNull(reduce(busy, SendAction.Confirm).second)
    }

    @Test fun `tracking follows status updates and records the recipient as sent-to on delivery`() {
        val s = reduce(atReview("50", setOf("Abebe Kebede")), SendAction.PurposeSelected(TransferPurpose.Family)).first
        val t = Transfer("t1", "Abebe Kebede", Money.eur(5000), Money(8000, "ETB"), TransferStatus.Created)
        var tracking = reduce(s, SendAction.TransferCreated(Result.success(t))).first
        assertEquals(SendStep.Tracking, tracking.step)
        tracking = reduce(tracking, SendAction.TransferUpdated(t.copy(status = TransferStatus.Delivered))).first
        assertEquals(TransferStatus.Delivered, tracking.transfer?.status)
        assertTrue("Abebe Kebede" in tracking.sentBefore)
        // An update for a different transfer is ignored.
        assertEquals(tracking, reduce(tracking, SendAction.TransferUpdated(t.copy(id = "other"))).first)
    }

    @Test fun `only an early transfer can be cancelled`() {
        val t = Transfer("t1", "Abebe Kebede", Money.eur(5000), Money(8000, "ETB"), TransferStatus.Sending)
        val s = SendState(step = SendStep.Tracking, transfer = t)
        assertNull(reduce(s, SendAction.CancelTransfer).second)
        val early = s.copy(transfer = t.copy(status = TransferStatus.Paid))
        assertNotNull(reduce(early, SendAction.CancelTransfer).second)
        val failed = reduce(early.copy(isBusy = true), SendAction.TransferCancelled(Result.failure(SendException(SendError.CancelTooLate)))).first
        assertEquals(SendError.CancelTooLate, failed.error)
    }
}

class SendSourceTest {
    private val held = mapOf("EUR" to 100_000L, "USD" to 50_000L, "GBP" to 0L)

    @Test fun listsEuroPlusFundedBalances() {
        assertEquals(listOf("EUR", "USD"), SendState(balances = held).sourceCurrencies)
        assertEquals(listOf("EUR"), SendState().sourceCurrencies)
    }

    @Test fun pickingASourceStartsTheAmountOver() {
        var s = SendState(balanceMinor = 100_000, balances = held)
        s = reduce(s, SendAction.Digit(5)).first
        val (next, effect) = reduce(s, SendAction.SourceSelected("USD"))
        assertEquals("USD", next.currency)
        assertEquals(50_000L, next.balanceMinor)
        assertEquals("", next.amountText)
        assertEquals(null, next.quote)
        assertEquals(null, effect)
        assertEquals(next, reduce(next, SendAction.SourceSelected("GBP")).first)
    }
}
