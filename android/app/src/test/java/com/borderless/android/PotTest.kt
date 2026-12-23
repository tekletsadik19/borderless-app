package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.pot.*
import com.borderless.android.wallet.PreviewWalletRepository
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class PotTest {
    private fun kotlinx.coroutines.test.TestScope.model(wallet: PreviewWalletRepository = PreviewWalletRepository(), pot: FamilyPot? = PreviewFamilyPotRepository.demoPot()) =
        PotModel(PreviewFamilyPotRepository(pot), wallet, TestScope(StandardTestDispatcher(testScheduler)))

    @Test fun `only owners manage members and only some roles withdraw`() {
        assertTrue(PotRole.Owner.canManageMembers); assertFalse(PotRole.Withdrawer.canManageMembers)
        assertTrue(PotRole.Withdrawer.canWithdraw); assertFalse(PotRole.Contributor.canWithdraw)
    }

    @Test fun `contributing takes the money from the balance and adds it to the pot`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load(); advanceUntilIdle()
        assertTrue(m.contribute(100))
        assertEquals(124_050L - 10_000L, wallet.balances.value[com.borderless.android.wallet.Currency.EUR])
        assertEquals(45_000L, m.state.value.pot!!.balance.minorUnits)
        assertEquals("You", m.state.value.pot!!.entries.first().memberName)
    }

    @Test fun `contributing more than you hold leaves everything unchanged`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load(); advanceUntilIdle()
        assertFalse(m.contribute(99_999))
        assertEquals(PotMessage.CouldNotTake, m.state.value.message)
        assertEquals(35_000L, m.state.value.pot!!.balance.minorUnits)
    }

    @Test fun `paying out more than the pot holds is refused`() = runTest {
        val m = model(); m.load(); advanceUntilIdle()
        assertFalse(m.payOut(1_000)); assertEquals(PotMessage.PotTooSmall, m.state.value.message)
        assertTrue(m.payOut(50)); assertEquals(30_000L, m.state.value.pot!!.balance.minorUnits)
    }

    @Test fun `a new pot has you as the owner and invites default to adding only`() = runTest {
        val m = model(pot = null); m.load(); advanceUntilIdle()
        assertNull(m.state.value.pot)
        m.create("Mom's care", "Mom"); advanceUntilIdle()
        assertEquals(PotRole.Owner, m.state.value.myRole)
        m.invite("Sara", PotRole.Contributor); advanceUntilIdle()
        assertEquals(2, m.state.value.pot!!.members.size)
    }
}
