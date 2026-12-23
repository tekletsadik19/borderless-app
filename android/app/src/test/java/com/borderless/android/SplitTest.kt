package com.borderless.android

import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import com.borderless.android.split.PreviewSplitRepository
import com.borderless.android.split.SplitCalculator
import com.borderless.android.split.SplitMode
import com.borderless.android.split.SplitModel
import com.borderless.android.split.SplitPhase
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.PreviewWalletRepository
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SplitTest {
    private val people = listOf("a", "b", "c").map { Recipient(it, it.uppercase(), it.uppercase(), PayoutRail.Telebirr, "0911223344") }
    private fun TestScope.model(wallet: PreviewWalletRepository, failing: Set<String> = emptySet()) =
        SplitModel(PreviewSplitRepository(failing, pause = 0), wallet, people, TestScope(StandardTestDispatcher(testScheduler)))

    @Test fun `parts always add up to the total`() {
        assertEquals(10_000L, SplitCalculator.divide(10_000, listOf(1, 1, 1)).sum())
        assertEquals(listOf(3_334L, 3_333L, 3_333L), SplitCalculator.divide(10_000, listOf(1, 1, 1)))
        assertEquals(listOf(0L, 0L), SplitCalculator.divide(0, listOf(1, 1)))
    }

    @Test fun `choosing people starts from an even split and needs two of them`() = runTest {
        val m = model(PreviewWalletRepository()); m.setTotal("90"); m.toggle(people[0])
        assertFalse(m.canReview())
        m.toggle(people[1]); m.toggle(people[2])
        assertEquals(listOf(34, 33, 33), m.state.value.selected.map { m.state.value.entries[it] })
        assertEquals(0, m.leftToAssign()); assertTrue(m.canReview())
        m.setEntry("a", "50"); assertEquals(-16, m.leftToAssign()); assertFalse(m.canReview())
    }

    @Test fun `amount mode uses typed euros and shows what is left`() = runTest {
        val m = model(PreviewWalletRepository()); m.toggle(people[0]); m.toggle(people[1]); m.setTotal("100"); m.setMode(SplitMode.Amount)
        assertEquals(listOf(50, 50), m.state.value.selected.map { m.state.value.entries[it] })
        m.setEntry("a", "30"); assertEquals(20, m.leftToAssign())
    }

    @Test fun `confirming debits once and a failed share is returned on its own`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet, failing = setOf("b"))
        m.setTotal("100"); m.toggle(people[0]); m.toggle(people[1]); m.review(); m.confirm(); advanceUntilIdle()
        assertEquals(SplitPhase.Done, m.state.value.phase)
        assertEquals(1, m.state.value.outcome!!.failedCount)
        assertEquals(124_050L - 10_000L + 5_000L, wallet.balances.value[Currency.EUR])
    }

    @Test fun `a balance too small leaves everything unchanged`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet)
        m.setTotal("99999"); m.toggle(people[0]); m.toggle(people[1]); m.review(); m.confirm(); advanceUntilIdle()
        assertEquals(SplitPhase.Failed, m.state.value.phase); assertEquals(124_050L, wallet.balances.value[Currency.EUR])
    }
}
