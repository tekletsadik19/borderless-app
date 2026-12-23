package com.borderless.android.recipients

import com.borderless.android.send.CashPickupLocation
import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import kotlinx.coroutines.delay

enum class RecipientError { NameMismatch, Duplicate, Network }

class RecipientException(val error: RecipientError) : Exception(error.name)

/** Where saved recipients live. The real implementation is a Connect client over `proto/borderless/recipients/v1`. */
interface RecipientsRepository {
    suspend fun list(): List<Recipient>

    /** The name the payout network has on file, or null when the account does not exist. Throws on a network failure. */
    suspend fun checkName(rail: PayoutRail, accountReference: String): String?

    /** Saves after the sender confirmed [confirmedResolvedName]. Throws [RecipientException]. */
    suspend fun add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String): Recipient
    suspend fun rename(id: String, displayName: String): Recipient
    suspend fun remove(id: String)
}

/** Preview-only fixture so the Recipients flows can be reviewed before the service is wired. */
class PreviewRecipientsRepository : RecipientsRepository {
    private val saved = mutableListOf(
        Recipient("1", "Abebe Kebede", "ABEBE KEBEDE TESFAYE", PayoutRail.Telebirr, "0911223344"),
        Recipient("2", "Marta Tesfaye", "MARTA TESFAYE GEBRE", PayoutRail.CbeBirr, "0922334455"),
        Recipient("3", "Yonas Alemu", "YONAS ALEMU HAILE", PayoutRail.Bank, "1000123456789"),
        Recipient("4", "Hanna Bekele", "HANNA BEKELE ASSEFA", PayoutRail.Telebirr, "0933445566"),
    )
    private var seq = 100
    private val fixtureNames = listOf("SELAM GIRMA WOLDE", "DAWIT HAILE MARIAM", "TIGIST ALEMAYEHU", "BIRUK TADESSE", "ROMAN ASFAW", "MEKDES YILMA")

    override suspend fun list(): List<Recipient> { delay(450); return saved.toList() }

    // Fixture rule: an account ending in 0000 does not exist; every other number resolves to a stable name.
    override suspend fun checkName(rail: PayoutRail, accountReference: String): String? {
        delay(600)
        if (accountReference.endsWith("0000")) return null
        return fixtureNames[accountReference.last().digitToInt() % fixtureNames.size]
    }

    override suspend fun add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String): Recipient {
        delay(500)
        if (saved.any { it.rail == rail && it.accountReference == accountReference }) throw RecipientException(RecipientError.Duplicate)
        if (rail != PayoutRail.CashPickup && checkName(rail, accountReference) != confirmedResolvedName) throw RecipientException(RecipientError.NameMismatch)
        return Recipient("r${++seq}", displayName, confirmedResolvedName, rail, accountReference).also { saved += it }
    }

    override suspend fun rename(id: String, displayName: String): Recipient {
        delay(300)
        val i = saved.indexOfFirst { it.id == id }.takeIf { it >= 0 } ?: throw RecipientException(RecipientError.Network)
        return saved[i].copy(displayName = displayName).also { saved[i] = it }
    }

    override suspend fun remove(id: String) {
        delay(300)
        if (!saved.removeAll { it.id == id }) throw RecipientException(RecipientError.Network)
    }
}

val CashPickupLocation.reference: String get() = id
