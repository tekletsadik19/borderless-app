package com.borderless.android.wallet

import com.borderless.android.home.Money
import java.text.DecimalFormatSymbols
import java.text.NumberFormat
import java.util.Locale
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlin.math.roundToLong

/** A currency a sender can hold and send from (iOS `Currency`). The receiving side is always ETB. */
enum class Currency(val code: String, val region: String, val etbRate: Double, val minimumSendMinor: Long, val presets: List<Int>) {
    EUR("EUR", "EU", 165.0, 500, listOf(50, 100, 200, 500)),
    USD("USD", "US", 142.0, 500, listOf(50, 100, 200, 500)),
    GBP("GBP", "GB", 192.0, 500, listOf(50, 100, 200, 500)),
    SEK("SEK", "SE", 14.9, 5_000, listOf(500, 1_000, 2_000, 5_000)),
    NOK("NOK", "NO", 14.2, 5_000, listOf(500, 1_000, 2_000, 5_000));

    fun money(minor: Long) = Money(minor, code)

    companion object { fun of(code: String) = entries.firstOrNull { it.code == code } }
}

/** How money gets into a balance. Bank is free; card carries a visible fee. */
enum class TopUpMethod(val feeRate: Double) { Bank(0.0), Card(0.01) }

data class TopUpQuote(val pay: Money, val fee: Money, val credited: Money, val method: TopUpMethod)

/** Stand-in pricing for the preview wallet. The real numbers come from the server; the client never decides them. */
object TopUp {
    fun minimum(c: Currency): Long = c.minimumSendMinor
    /** About EUR 5,000 per top-up, in each currency. */
    fun maximum(c: Currency): Long = (5_000 * 100 * Currency.EUR.etbRate / c.etbRate).roundToLong()

    /** The fee comes on top, so the amount typed is what lands in the balance. */
    fun quote(amount: Money, method: TopUpMethod): TopUpQuote {
        val fee = (amount.minorUnits * method.feeRate).roundToLong()
        return TopUpQuote(Money(amount.minorUnits + fee, amount.currency), Money(fee, amount.currency), amount, method)
    }
}

data class Conversion(val from: Money, val fee: Money, val rate: Double, val to: Money)

object Exchange {
    /** Taken from the amount being converted, before the rate is applied. */
    const val FEE_RATE = 0.005
    fun rate(from: Currency, to: Currency) = from.etbRate / to.etbRate

    fun compute(from: Money, to: Currency): Conversion {
        val source = Currency.of(from.currency) ?: Currency.EUR
        val fee = (from.minorUnits * FEE_RATE).roundToLong()
        val rate = rate(source, to)
        return Conversion(from, Money(fee, from.currency), rate, to.money(((from.minorUnits - fee) * rate).roundToLong()))
    }
}

/** Everything held, in euro, at the stand-in mid-market rates. For totals only, never for settlement. */
fun Map<Currency, Long>.totalInEuro(): Money =
    Money.eur(entries.sumOf { (c, minor) -> (minor * c.etbRate / Currency.EUR.etbRate).roundToLong() })

/** "1.16" for a rate above one, "0.0862" below it, so small rates keep their meaning. */
fun Double.rateText(locale: Locale = Locale.getDefault()): String =
    NumberFormat.getNumberInstance(locale).apply {
        val digits = if (this@rateText < 1) 4 else 2
        minimumFractionDigits = digits; maximumFractionDigits = digits
    }.format(this)

/**
 * What the sender has typed on the number pad, with the same rules as the Send screen:
 * up to five whole digits and two decimals (iOS `AmountEntry`).
 */
data class AmountEntry(val text: String = "") {
    fun digit(d: Int): AmountEntry {
        if (d !in 0..9) return this
        val parts = text.split('.')
        return when {
            parts.size == 2 -> if (parts[1].length < 2) copy(text + d) else this
            text == "0" -> copy(d.toString())
            text.length < MAX_INTEGER_DIGITS -> copy(text + d)
            else -> this
        }
    }

    fun decimal() = if ('.' in text) this else copy(if (text.isEmpty()) "0." else "$text.")
    fun delete() = if (text.isEmpty()) this else copy(text.dropLast(1))
    fun clear() = AmountEntry()
    fun withWhole(whole: Int) = whole.toString().fold(AmountEntry()) { e, ch -> e.digit(ch.digitToInt()) }

    fun money(currency: Currency): Money? {
        if (text.isEmpty()) return null
        val value = text.toBigDecimalOrNull() ?: return null
        val cents = value.movePointRight(2).setScale(0, java.math.RoundingMode.HALF_EVEN).toLong()
        return if (cents > 0) currency.money(cents) else null
    }

    /** The typed digits with thousands separators, never rounding what was typed. */
    fun display(locale: Locale = Locale.getDefault()): String {
        if (text.isEmpty()) return "0"
        val parts = text.split('.')
        val integer = NumberFormat.getIntegerInstance(locale).format(parts[0].toLongOrNull() ?: 0)
        return if (parts.size == 2) integer + DecimalFormatSymbols.getInstance(locale).decimalSeparator + parts[1] else integer
    }

    companion object { const val MAX_INTEGER_DIGITS = 5 }
}

/** Where the wallet lives. The real one is a Connect client over `proto/borderless/wallet/v1`. */
/** Money moving in the wallet that is not a transfer (iOS `WalletEntry`). */
sealed interface WalletEntryKind {
    data class TopUp(val method: TopUpMethod) : WalletEntryKind
    data class Conversion(val to: Money) : WalletEntryKind
    data object Refund : WalletEntryKind
    data class Savings(val deposited: Boolean) : WalletEntryKind
}
data class WalletEntry(val id: String, val kind: WalletEntryKind, val money: Money, val date: java.time.LocalDateTime)

interface WalletRepository {
    val balances: StateFlow<Map<Currency, Long>>
    /** Top-ups, conversions and Savings moves, newest first. */
    val entries: StateFlow<List<WalletEntry>>
    /** Adds money that arrived by [method]. Idempotent per [reference]. */
    suspend fun credit(money: Money, method: TopUpMethod, reference: String)
    /** Swaps [from] for [to] between two balances. Idempotent per [reference]. */
    suspend fun convert(from: Money, to: Money, reference: String)
    /** Takes [money] out of the matching balance for a service (a pot, a bill, a split). Idempotent per [reference]. Throws [WalletFailure] when it cannot. */
    suspend fun debit(money: Money, reference: String)
    /** Puts back what [debit] took, when the service then refused. Idempotent per [reference]. */
    suspend fun refund(money: Money, reference: String)
}

class WalletFailure(val insufficientFunds: Boolean = false) : Exception()

/** Simulated wallet: a lived-in sender. Never real money. */
class PreviewWalletRepository(
    seed: Map<Currency, Long> = mapOf(Currency.EUR to 124_050L, Currency.USD to 32_000L, Currency.SEK to 450_000L),
    private val failNext: () -> Boolean = { false },
) : WalletRepository {
    private val held = MutableStateFlow(seed)
    private val applied = mutableSetOf<String>()
    override val balances: StateFlow<Map<Currency, Long>> = held.asStateFlow()
    private val ledger = MutableStateFlow<List<WalletEntry>>(emptyList())
    override val entries: StateFlow<List<WalletEntry>> = ledger.asStateFlow()
    private fun record(reference: String, kind: WalletEntryKind, money: Money) =
        ledger.update { listOf(WalletEntry(reference, kind, money, java.time.LocalDateTime.now())) + it }

    override suspend fun credit(money: Money, method: TopUpMethod, reference: String) {
        // A bank confirms in a moment; a card authorises a little faster.
        delay(if (method == TopUpMethod.Bank) 1_600 else 1_000)
        if (failNext()) throw WalletFailure()
        val c = Currency.of(money.currency) ?: return
        if (!applied.add(reference)) return
        held.update { it + (c to (it[c] ?: 0) + money.minorUnits) }
        record(reference, WalletEntryKind.TopUp(method), money)
    }

    override suspend fun debit(money: Money, reference: String) {
        delay(300)
        if (failNext()) throw WalletFailure()
        val c = Currency.of(money.currency) ?: throw WalletFailure()
        if (!applied.add(reference)) return
        if ((held.value[c] ?: 0) < money.minorUnits) { applied.remove(reference); throw WalletFailure() }
        held.update { it + (c to (it[c] ?: 0) - money.minorUnits) }
        // Only Savings shows in the history; a pot, a bill or a split has its own page.
        if (reference.startsWith("savings-in-")) record(reference, WalletEntryKind.Savings(true), money)
    }

    override suspend fun refund(money: Money, reference: String) {
        val c = Currency.of(money.currency) ?: return
        if (!applied.add(reference)) return
        held.update { it + (c to (it[c] ?: 0) + money.minorUnits) }
        if (reference.startsWith("savings-out-")) record(reference, WalletEntryKind.Savings(false), money)
    }

    override suspend fun convert(from: Money, to: Money, reference: String) {
        delay(700)
        if (failNext()) throw WalletFailure()
        val s = Currency.of(from.currency) ?: return
        val t = Currency.of(to.currency) ?: return
        if (!applied.add(reference)) return
        if ((held.value[s] ?: 0) < from.minorUnits) { applied.remove(reference); throw WalletFailure() }
        held.update { it + (s to (it[s] ?: 0) - from.minorUnits) + (t to (it[t] ?: 0) + to.minorUnits) }
        record(reference, WalletEntryKind.Conversion(to), from)
    }
}
