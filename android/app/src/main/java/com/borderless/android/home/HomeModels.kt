package com.borderless.android.home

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
    val statusLabel: String,
    val tone: TransferTone,
    val whenLabel: String,
)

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
class PreviewHomeRepository : HomeRepository {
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
            TransferItem("t1", "Marta Tesfaye", Money.eur(250_00), Money(40_612_50, "ETB"), "On its way", TransferTone.Progress, "Today"),
            TransferItem("t2", "Abebe Kebede", Money.eur(100_00), Money(16_252_50, "ETB"), "Delivered", TransferTone.Done, "Yesterday"),
            TransferItem("t3", "Yonas Alemu", Money.eur(60_00), Money(9_751_50, "ETB"), "Delivered", TransferTone.Done, "12 Dec"),
            TransferItem("t4", "Hanna Bekele", Money.eur(40_00), Money(6_501_00, "ETB"), "Couldn't complete", TransferTone.Failed, "9 Dec"),
        ),
    )
}
