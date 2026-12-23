package com.borderless.android

import com.borderless.android.bills.BillMessage
import com.borderless.android.bills.BillPayModel
import com.borderless.android.bills.BillPhase
import com.borderless.android.bills.PreviewBillPayRepository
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
class BillPayTest {
    private fun TestScope.model(wallet: PreviewWalletRepository, repo: PreviewBillPayRepository = PreviewBillPayRepository(0), balance: Long = 124_050) =
        BillPayModel(repo, wallet, balance, TestScope(StandardTestDispatcher(testScheduler)))

    private fun BillPayModel.toAmount(ref: String = "123456") {
        load(); setCategory(null)
    }

    @Test fun `categories with no biller are hidden and search narrows the list`() = runTest {
        val m = model(PreviewWalletRepository()); m.load(); advanceUntilIdle()
        assertEquals(5, m.state.value.categories.size)
        m.setSearch("hospital"); assertEquals(2, m.state.value.visible.size)
        m.setSearch(""); m.setCategory(com.borderless.android.bills.BillCategory.Airtime); assertEquals(1, m.state.value.visible.size)
    }

    @Test fun `the name is checked before the amount step and a short number is refused`() = runTest {
        val m = model(PreviewWalletRepository()); m.load(); advanceUntilIdle()
        m.choose(m.state.value.billers.first()); m.setReference("123"); m.confirmReference(); advanceUntilIdle()
        assertTrue(m.state.value.referenceError); m.continueToAmount(); assertEquals(BillPhase.Reference, m.state.value.phase)
        m.setReference("123456"); m.confirmReference(); advanceUntilIdle()
        assertNotNull(m.state.value.confirmedName); m.continueToAmount(); assertEquals(BillPhase.Amount, m.state.value.phase)
        m.setReference("1234567"); assertNull(m.state.value.confirmedName)
    }

    @Test fun `paying debits the quote once and gives a receipt`() = runTest {
        val wallet = PreviewWalletRepository(); val m = model(wallet); m.load(); advanceUntilIdle()
        m.choose(m.state.value.billers.first()); m.setReference("123456"); m.confirmReference(); advanceUntilIdle(); m.continueToAmount()
        m.setAmount("1650"); advanceUntilIdle(); val pay = m.quote().pay.minorUnits
        assertEquals(1_010L, pay)
        assertTrue(m.canPay()); m.pay(); advanceUntilIdle()
        assertEquals(BillPhase.Receipt, m.state.value.phase)
        assertEquals(124_050L - pay, wallet.balances.value[Currency.EUR])
    }

    @Test fun `a gift voucher comes with a code`() = runTest {
        val m = model(PreviewWalletRepository()); m.load(); advanceUntilIdle()
        m.choose(m.state.value.billers.last()); m.setReference("0911223344"); m.confirmReference(); advanceUntilIdle(); m.continueToAmount()
        m.setAmount("500"); advanceUntilIdle(); m.pay(); advanceUntilIdle()
        assertTrue(m.state.value.receipt!!.voucherCode!!.startsWith("BL-"))
    }

    @Test fun `too small or too large an amount cannot be paid`() = runTest {
        val m = model(PreviewWalletRepository(), balance = 200); m.setAmount("49"); advanceUntilIdle(); assertFalse(m.canPay())
        m.setAmount("500"); advanceUntilIdle(); assertFalse(m.canPay())
    }

    @Test fun `a refused payment puts the money back`() = runTest {
        val wallet = PreviewWalletRepository(); val repo = PreviewBillPayRepository(0).also { it.frozen = true }
        val m = model(wallet, repo); m.load(); advanceUntilIdle()
        m.choose(m.state.value.billers.first()); m.setReference("123456"); m.confirmReference(); advanceUntilIdle(); m.continueToAmount()
        m.setAmount("1650"); advanceUntilIdle(); m.pay(); advanceUntilIdle()
        assertEquals(BillMessage.NotThrough, m.state.value.message)
        assertEquals(124_050L, wallet.balances.value[Currency.EUR])
    }
}
