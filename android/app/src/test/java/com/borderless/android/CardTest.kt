package com.borderless.android

import com.borderless.android.card.CardModel
import com.borderless.android.card.PreviewCardRepository
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.PreviewWalletRepository
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class CardTest {
    private fun TestScope.model(wallet: PreviewWalletRepository, amount: Long = 1_000) =
        CardModel(PreviewCardRepository(wallet), { Currency.EUR }, TestScope(StandardTestDispatcher(testScheduler)), pick = { it.first() }, amount = { amount })

    @Test fun `there is no card until one is issued`() = runTest {
        val m = model(PreviewWalletRepository()); m.load(); advanceUntilIdle()
        assertNull(m.state.value.card); assertFalse(m.state.value.loading)
        m.issue(); advanceUntilIdle()
        assertNotNull(m.state.value.card); assertEquals(4, m.state.value.card!!.last4.length)
    }

    @Test fun `a purchase debits the card's balance and shows in activity`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load(); m.issue(); advanceUntilIdle()
        m.simulatePurchase(); advanceUntilIdle()
        assertEquals(124_050L - 1_000L, wallet.balances.value[Currency.EUR])
        assertEquals(1, m.state.value.transactions.size)
        assertEquals("Café Nord", m.state.value.transactions.first().merchant)
    }

    @Test fun `a frozen card declines and unfreezing lets payments through`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load(); m.issue(); advanceUntilIdle()
        m.setFrozen(true); advanceUntilIdle(); assertTrue(m.state.value.card!!.isFrozen)
        m.simulatePurchase(); advanceUntilIdle()
        assertEquals(124_050L, wallet.balances.value[Currency.EUR]); assertTrue(m.state.value.transactions.isEmpty()); assertTrue(m.state.value.failed)
        m.setFrozen(false); advanceUntilIdle(); m.simulatePurchase(); advanceUntilIdle()
        assertEquals(1, m.state.value.transactions.size)
    }

    @Test fun `a purchase bigger than the balance is declined`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet, amount = 999_999); m.load(); m.issue(); advanceUntilIdle()
        m.simulatePurchase(); advanceUntilIdle()
        assertEquals(124_050L, wallet.balances.value[Currency.EUR]); assertTrue(m.state.value.failed)
    }
}
