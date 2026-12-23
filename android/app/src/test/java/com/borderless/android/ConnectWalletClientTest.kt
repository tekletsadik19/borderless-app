package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.wallet.ConnectWalletClient
import com.borderless.android.wallet.TopUpMethod
import com.borderless.android.wallet.WalletEntryKind
import com.borderless.android.wallet.WalletFailure
import com.borderless.common.v1.money
import com.borderless.wallet.v1.EntryKind
import com.borderless.wallet.v1.MoveStatus
import com.borderless.wallet.v1.walletEntry
import com.borderless.wallet.v1.TopUpMethod as ProtoMethod
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class ConnectWalletClientTest {
    @Test fun topUpEntryKeepsMethodAndAmount() {
        val e = ConnectWalletClient.entry(walletEntry {
            id = "r1"; kind = EntryKind.ENTRY_KIND_TOP_UP; method = ProtoMethod.TOP_UP_METHOD_CARD
            this.money = money { currencyCode = "EUR"; minorUnits = 10_000 }; createdAtUnix = 1_700_000_000
        })!!
        assertEquals(WalletEntryKind.TopUp(TopUpMethod.Card), e.kind)
        assertEquals(Money(10_000, "EUR"), e.money)
    }

    @Test fun conversionCarriesTheOtherSide() {
        val e = ConnectWalletClient.entry(walletEntry {
            id = "c1"; kind = EntryKind.ENTRY_KIND_CONVERSION
            this.money = money { currencyCode = "EUR"; minorUnits = 5_000 }
            counterMoney = money { currencyCode = "USD"; minorUnits = 5_400 }
        })!!
        assertEquals(WalletEntryKind.Conversion(Money(5_400, "USD")), e.kind)
    }

    @Test fun unknownKindIsDropped() {
        assertNull(ConnectWalletClient.entry(walletEntry { id = "x"; kind = EntryKind.ENTRY_KIND_UNSPECIFIED }))
    }

    @Test fun onlyASettledMovePasses() {
        ConnectWalletClient.require(MoveStatus.MOVE_STATUS_SETTLED, "")
        try { ConnectWalletClient.require(MoveStatus.MOVE_STATUS_FAILED, "INSUFFICIENT_FUNDS"); fail() }
        catch (e: WalletFailure) { assertTrue(e.insufficientFunds) }
        try { ConnectWalletClient.require(MoveStatus.MOVE_STATUS_FAILED, "OTHER"); fail() }
        catch (e: WalletFailure) { assertTrue(!e.insufficientFunds) }
    }
}
