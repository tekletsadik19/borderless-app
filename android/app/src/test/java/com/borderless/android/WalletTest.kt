package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.wallet.*
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import java.util.Locale

@OptIn(ExperimentalCoroutinesApi::class)
class WalletTest {
    @Test fun `amount entry allows five whole digits and two decimals`() {
        var e = AmountEntry()
        "123456".forEach { e = e.digit(it.digitToInt()) }
        assertEquals("12345", e.text)
        e = e.decimal().digit(6).digit(7).digit(8)
        assertEquals("12345.67", e.text)
    }

    @Test fun `a leading zero is replaced and a lone decimal starts at zero`() {
        assertEquals("5", AmountEntry("0").digit(5).text)
        assertEquals("0.", AmountEntry().decimal().text)
        assertEquals("1.5", AmountEntry("1.").digit(5).decimal().text)
    }

    @Test fun `typed digits are shown with separators and never rounded`() {
        assertEquals("1,234.5", AmountEntry("1234.5").display(Locale.US))
        assertEquals("0", AmountEntry().display(Locale.US))
    }

    @Test fun `entry becomes minor units`() {
        assertEquals(Money(1_050, "EUR"), AmountEntry("10.5").money(Currency.EUR))
        assertNull(AmountEntry("0").money(Currency.EUR))
    }

    @Test fun `bank top-up is free and card adds one percent on top`() {
        val a = Money(10_000, "EUR")
        assertEquals(0, TopUp.quote(a, TopUpMethod.Bank).fee.minorUnits)
        val card = TopUp.quote(a, TopUpMethod.Card)
        assertEquals(100, card.fee.minorUnits)
        assertEquals(10_100, card.pay.minorUnits)
        assertEquals(10_000, card.credited.minorUnits)
    }

    @Test fun `conversion takes the fee before the rate`() {
        val c = Exchange.compute(Money(10_000, "EUR"), Currency.USD)
        assertEquals(50, c.fee.minorUnits)
        assertEquals(((10_000 - 50) * (165.0 / 142.0)).let { Math.round(it) }, c.to.minorUnits)
    }

    @Test fun `total in euro uses the stand-in rates`() {
        val total = mapOf(Currency.EUR to 124_050L, Currency.USD to 32_000L, Currency.SEK to 450_000L).totalInEuro()
        assertEquals("EUR", total.currency)
        assertEquals(192_225.0, total.minorUnits.toDouble(), 1.0)
    }

    @Test fun `adding money credits the balance once and reports a receipt`() = runTest {
        val wallet = PreviewWalletRepository()
        val model = AddMoneyModel(wallet, TestScope(StandardTestDispatcher(testScheduler)), Currency.EUR)
        model.setAmount(100)
        model.submit()
        advanceUntilIdle()
        val s = model.state.value
        assertEquals(WalletPhase.Done, s.phase)
        assertEquals(124_050L + 10_000L, wallet.balances.value[Currency.EUR])
        assertEquals(134_050L, s.receipt!!.balance.minorUnits)
    }

    @Test fun `a failed top-up returns to editing and keeps the reference for the retry`() = runTest {
        var fail = true
        val wallet = PreviewWalletRepository(failNext = { fail })
        val model = AddMoneyModel(wallet, TestScope(StandardTestDispatcher(testScheduler)), Currency.EUR)
        model.setAmount(50)
        model.submit(); advanceUntilIdle()
        assertTrue(model.state.value.failed)
        assertEquals(WalletPhase.Editing, model.state.value.phase)
        assertEquals(124_050L, wallet.balances.value[Currency.EUR])
        fail = false
        model.submit(); advanceUntilIdle()
        assertEquals(WalletPhase.Done, model.state.value.phase)
        assertEquals(129_050L, wallet.balances.value[Currency.EUR])
    }

    @Test fun `limits are enforced`() {
        val small = AddMoneyState(Currency.EUR, entry = AmountEntry("1"))
        assertTrue(small.limit is TopUpLimit.TooSmall)
        assertFalse(small.canSubmit)
        val big = AddMoneyState(Currency.EUR, entry = AmountEntry("9999"))
        assertTrue(big.limit is TopUpLimit.TooLarge)
    }

    @Test fun `converting moves money between balances and cannot exceed what is held`() = runTest {
        val wallet = PreviewWalletRepository()
        val model = ConvertModel(wallet, TestScope(StandardTestDispatcher(testScheduler)), Currency.EUR)
        model.selectTo(Currency.USD)
        "100".forEach { model.digit(it.digitToInt()) }
        assertTrue(model.canSubmit(model.state.value))
        model.submit(); advanceUntilIdle()
        assertEquals(WalletPhase.Done, model.state.value.phase)
        assertEquals(124_050L - 10_000L, wallet.balances.value[Currency.EUR])
        assertTrue(wallet.balances.value[Currency.USD]!! > 32_000L)

        val over = ConvertModel(PreviewWalletRepository(), TestScope(StandardTestDispatcher(testScheduler)), Currency.EUR)
        "99999".forEach { over.digit(it.digitToInt()) }
        assertTrue(over.isOverBalance(over.state.value))
        assertFalse(over.canSubmit(over.state.value))
    }

    @Test fun `only currencies you hold can be converted from`() {
        val model = ConvertModel(PreviewWalletRepository(), TestScope(), Currency.EUR)
        assertEquals(setOf(Currency.EUR, Currency.USD, Currency.SEK), model.sources().toSet())
    }
}
