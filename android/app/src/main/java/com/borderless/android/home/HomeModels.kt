package com.borderless.android.home

import com.borderless.android.R
import com.borderless.android.send.TransferPurpose
import java.math.BigDecimal
import com.borderless.android.settings.VerificationStatus
import java.text.NumberFormat
import java.util.Locale

/** Money is integer minor units end to end; the client never does float math on it. */
data class Money(val minorUnits: Long, val currency: String) {
    /** "1,240.50"; the symbol is drawn separately so it can be lighter than the figure. */
    fun digits(locale: Locale = Locale.getDefault(), fraction: Int = 2): String =
        NumberFormat.getNumberInstance(locale).apply {
            minimumFractionDigits = fraction; maximumFractionDigits = fraction
        }.format(BigDecimal.valueOf(minorUnits, 2))

    fun formatted(locale: Locale = Locale.getDefault()): String {
        val symbol = symbols[currency]
        return if (symbol != null) "$symbol${digits(locale)}" else "$currency ${digits(locale)}"
    }

    /** Whole units only, for estimates and summaries: "ETB 16,500". */
    fun compact(locale: Locale = Locale.getDefault()): String {
        val symbol = symbols[currency]
        val whole = digits(locale, 0)
        return if (symbol != null) "$symbol$whole" else "$currency $whole"
    }

    companion object {
        fun etb(minor: Long) = Money(minor, "ETB")
        val symbols = mapOf("EUR" to "€", "USD" to "$", "GBP" to "£")
        fun eur(minor: Long) = Money(minor, "EUR")
    }
}

data class Balance(val money: Money, val flag: String) {
    val code get() = money.currency
}

enum class TransferTone { Done, Progress, Failed }

data class TransferItem(
    val id: String,
    val recipientName: String,
    val send: Money,
    val receive: Money,
    @androidx.annotation.StringRes val statusRes: Int,
    val tone: TransferTone,
    val createdAt: java.time.LocalDateTime,
    val purpose: com.borderless.android.send.TransferPurpose? = null,
    val refunded: Boolean = false,
) {
    /** The first eight characters of the id, upper case: what a sender quotes to support. */
    val reference get() = id.take(8).uppercase()
}

data class RecipientItem(val id: String, val name: String)

data class HomeData(
    val firstName: String,
    val lastName: String = "",
    val verification: VerificationStatus = VerificationStatus.Verified,
    val totalEuro: Money,
    val balances: List<Balance>,
    val recipients: List<RecipientItem>,
    val transfers: List<TransferItem>,
)

/** Where Home gets its data. The real implementation is a Connect client over `proto/`. */
interface HomeRepository {
    suspend fun load(): HomeData
}

/** Preview-only data so the shell can be designed and reviewed before the wallet API is wired. */
class PreviewHomeRepository(private val now: java.time.LocalDateTime = java.time.LocalDateTime.now()) : HomeRepository {
    override suspend fun load() = HomeData(
        firstName = "Dawit",
        lastName = "Bekele",
        verification = VerificationStatus.NotStarted,
        totalEuro = Money.eur(1_452_00 + 48_20),
        balances = listOf(
            Balance(Money.eur(1_240_50), "EU"),
            Balance(Money(85_00, "USD"), "US"),
            Balance(Money(48_200_00, "ETB"), "ET"),
        ),
        recipients = listOf(
            RecipientItem("1", "Abebe Kebede"), RecipientItem("2", "Marta Tesfaye"),
            RecipientItem("3", "Yonas Alemu"), RecipientItem("4", "Hanna Bekele"),
        ),
        transfers = listOf(
            TransferItem("t1", "Marta Tesfaye", Money.eur(250_00), Money(40_612_50, "ETB"), R.string.on_its_way, TransferTone.Progress, now, TransferPurpose.Family),
            TransferItem("t2", "Abebe Kebede", Money.eur(100_00), Money(16_252_50, "ETB"), R.string.delivered, TransferTone.Done, now.minusDays(1), TransferPurpose.Education),
            TransferItem("t3", "Yonas Alemu", Money.eur(60_00), Money(9_751_50, "ETB"), R.string.delivered, TransferTone.Done, now.minusDays(7), TransferPurpose.Gift),
            TransferItem("t4", "Hanna Bekele", Money.eur(40_00), Money(6_501_00, "ETB"), R.string.couldn_t_complete, TransferTone.Failed, now.minusDays(10), TransferPurpose.Medical, refunded = true),
            TransferItem("t5", "Abebe Kebede", Money.eur(120_00), Money(19_503_00, "ETB"), R.string.delivered, TransferTone.Done, now.minusMonths(1), TransferPurpose.Family),
            TransferItem("t6", "Marta Tesfaye", Money.eur(80_00), Money(13_002_00, "ETB"), R.string.delivered, TransferTone.Done, now.minusMonths(2), TransferPurpose.Housing),
        ),
    )
}
