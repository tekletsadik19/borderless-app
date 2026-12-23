package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.savings.PreviewSavingsRepository
import com.borderless.android.savings.SavingsFormat
import com.borderless.android.savings.SavingsMessage
import com.borderless.android.savings.SavingsModel
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.PreviewWalletRepository
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SavingsTest {
    private fun TestScope.model(wallet: PreviewWalletRepository, repo: PreviewSavingsRepository = PreviewSavingsRepository.demo(pause = 0), frozen: Boolean = false, confirm: Boolean = true) =
        SavingsModel(repo, wallet, TestScope(StandardTestDispatcher(testScheduler)), frozen = { frozen }, confirm = { confirm })

    @Test fun `yearly estimate is floored and never a promise at zero`() {
        assertEquals(1_500L, SavingsFormat.yearlyEstimate(Money.eur(50_000), 300).minorUnits)
        assertEquals(0L, SavingsFormat.yearlyEstimate(Money.eur(0), 300).minorUnits)
        assertEquals(0L, SavingsFormat.yearlyEstimate(Money.eur(50_000), 0).minorUnits)
        assertEquals(listOf(50, 100, 200), SavingsFormat.presets(250))
    }

    @Test fun `adding moves money from the balance into savings`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load()
        assertTrue(m.moveIn(100, "ok"))
        assertEquals(124_050L - 10_000L, wallet.balances.value[Currency.EUR])
        assertEquals(60_000L, m.state.value.savingsBalance.minorUnits)
    }

    @Test fun `withdrawing puts it back in the balance`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load()
        assertTrue(m.moveOut(200, "ok"))
        assertEquals(124_050L + 20_000L, wallet.balances.value[Currency.EUR]); assertEquals(30_000L, m.state.value.savingsBalance.minorUnits)
    }

    @Test fun `asking for more than either side holds changes nothing`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load()
        assertFalse(m.moveIn(99_999, "ok")); assertEquals(SavingsMessage.WalletShort, m.state.value.message)
        assertFalse(m.moveOut(999, "ok")); assertEquals(SavingsMessage.SavingsShort, m.state.value.message)
        assertEquals(124_050L, wallet.balances.value[Currency.EUR])
    }

    @Test fun `an unconfirmed move does not happen and a held account cannot move money`() = runTest {
        val wallet = PreviewWalletRepository()
        val unconfirmed = model(wallet, confirm = false); unconfirmed.load()
        assertFalse(unconfirmed.moveIn(10, "ok")); assertEquals(SavingsMessage.NotConfirmed, unconfirmed.state.value.message)
        val held = model(wallet, frozen = true); held.load()
        assertFalse(held.moveIn(10, "ok")); assertEquals(SavingsMessage.OnHold, held.state.value.message)
        assertEquals(124_050L, wallet.balances.value[Currency.EUR])
    }

    @Test fun `a refusal from savings leaves the balance alone`() = runTest {
        val wallet = PreviewWalletRepository(); val repo = PreviewSavingsRepository.demo(pause = 0).also { it.frozen = true }
        val m = model(wallet, repo); m.load()
        assertFalse(m.moveIn(10, "ok")); assertEquals(SavingsMessage.OnHold, m.state.value.message)
        assertEquals(124_050L, wallet.balances.value[Currency.EUR])
    }
}
