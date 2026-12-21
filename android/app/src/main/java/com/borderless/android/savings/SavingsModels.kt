package com.borderless.android.savings

import com.borderless.android.home.Money
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDate
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

enum class SavingsDirection { Deposited, Withdrawn }

/** One day's yield, credited to the Savings balance. */
data class YieldCredit(val day: LocalDate, val amount: Money)

/** What the Savings screen shows. The rate is a variable quote, never a promise (iOS `SavingsOverview`). */
data class SavingsOverview(
    val balance: Money,
    /** Annual rate in basis points: 300 is 3.00%. */
    val annualBasisPoints: Int,
    /** When the partner quoted the rate; null when it is unavailable. */
    val rateAsOf: LocalDate?,
    val earnedThisMonth: Money,
    /** Newest first. */
    val recentCredits: List<YieldCredit>,
) {
    val rateAvailable get() = rateAsOf != null
    /** "3.00%", for display only. */
    fun ratePercent(locale: java.util.Locale = java.util.Locale.getDefault()) = String.format(locale, "%.2f%%", annualBasisPoints / 100.0)
}

enum class SavingsFailure { InsufficientFunds, PartnerUnavailable, Declined, Frozen, Other }
data class SavingsMoveResult(val balance: Money, val failure: SavingsFailure? = null) { val settled get() = failure == null }

class SavingsException : Exception()

/** Savings, in euro. Moves are idempotent per key (iOS `SavingsClient`). */
interface SavingsRepository {
    /** True when the service posts the wallet side of a move itself, so the app must not debit or refund the wallet too. */
    val movesWalletItself: Boolean get() = false
    suspend fun overview(): SavingsOverview
    /** Moves [money] from the wallet into Savings. The caller takes it out of the wallet after Savings accepts. */
    suspend fun moveIn(money: Money, key: String): SavingsMoveResult
    suspend fun moveOut(money: Money, key: String): SavingsMoveResult
}

class PreviewSavingsRepository(balance: Long = 0, credits: List<YieldCredit> = emptyList(), private val pause: Long = 300) : SavingsRepository {
    companion object {
        const val DEMO_RATE = 300
        fun demo(today: LocalDate = LocalDate.now(), pause: Long = 300): PreviewSavingsRepository {
            val balance = 50_000L
            val daily = balance * DEMO_RATE / 10_000 / 365
            return PreviewSavingsRepository(balance, (1..4).map { YieldCredit(today.minusDays(it.toLong()), Money.eur(daily)) }, pause)
        }
    }

    private var balance = balance
    private val credits = credits
    private val settled = mutableMapOf<String, SavingsMoveResult>()
    var frozen = false

    override suspend fun overview(): SavingsOverview {
        delay(pause)
        return SavingsOverview(Money.eur(balance), DEMO_RATE, LocalDate.now(), Money.eur(credits.sumOf { it.amount.minorUnits }), credits)
    }

    override suspend fun moveIn(money: Money, key: String): SavingsMoveResult {
        delay(pause)
        if (money.minorUnits <= 0 || money.currency != "EUR") throw SavingsException()
        settled[key]?.let { return it }
        if (frozen) return SavingsMoveResult(Money.eur(balance), SavingsFailure.Frozen)
        balance += money.minorUnits
        return SavingsMoveResult(Money.eur(balance)).also { settled[key] = it }
    }

    override suspend fun moveOut(money: Money, key: String): SavingsMoveResult {
        delay(pause)
        if (money.minorUnits <= 0 || money.currency != "EUR") throw SavingsException()
        settled[key]?.let { return it }
        if (frozen) return SavingsMoveResult(Money.eur(balance), SavingsFailure.Frozen)
        if (balance < money.minorUnits) return SavingsMoveResult(Money.eur(balance), SavingsFailure.InsufficientFunds)
        balance -= money.minorUnits
        return SavingsMoveResult(Money.eur(balance)).also { settled[key] = it }
    }
}

object SavingsFormat {
    /** About what [balance] earns in a year at [basisPoints], floored to the cent. An illustration, never a promise. */
    fun yearlyEstimate(balance: Money, basisPoints: Int): Money {
        if (balance.minorUnits <= 0 || basisPoints <= 0) return Money(0, balance.currency)
        val product = try { Math.multiplyExact(balance.minorUnits, basisPoints.toLong()) } catch (_: ArithmeticException) { return Money(Long.MAX_VALUE / 10_000, balance.currency) }
        return Money(product / 10_000, balance.currency)
    }

    /** The one-tap amounts that fit within [limitEuros]. */
    fun presets(limitEuros: Long) = Currency.EUR.presets.filter { it <= limitEuros }
}

enum class SavingsMessage { WalletShort, SavingsShort, NotConfirmed, OnHold, CouldNotReach, Busy, Declined, Other }

data class SavingsState(
    val overview: SavingsOverview? = null,
    val loading: Boolean = true,
    val loadFailed: Boolean = false,
    val message: SavingsMessage? = null,
    val pendingEuros: Int? = null,
) {
    val savingsBalance get() = overview?.balance ?: Money.eur(0)
    val isEmpty get() = (overview?.balance?.minorUnits ?: 0) == 0L && (overview?.recentCredits?.isEmpty() ?: true)
}

/**
 * Money moves in two halves, Savings and the wallet, in an order that never leaves it in neither place.
 * Into Savings: Savings takes it first, then the wallet lets it go; if the wallet refuses, Savings hands it back.
 * Out of Savings: Savings releases it first, then the wallet takes it. A retry reuses its key (iOS `SavingsViewModel`).
 */
class SavingsModel(
    private val repo: SavingsRepository,
    private val wallet: WalletRepository,
    private val scope: CoroutineScope,
    private val frozen: () -> Boolean = { false },
    private val reload: suspend () -> Unit = {},
    /** Asks the person to confirm (biometrics when they are on). True means go ahead. */
    private val confirm: suspend (reason: String) -> Boolean = { true },
) {
    private data class Attempt(val direction: SavingsDirection, val money: Money, val key: String)

    private val mutable = MutableStateFlow(SavingsState())
    val state: StateFlow<SavingsState> = mutable.asStateFlow()
    private var attempt: Attempt? = null

    fun walletBalance(): Money = Money.eur(wallet.balances.value[Currency.EUR] ?: 0)

    suspend fun load() {
        mutable.update { it.copy(loading = it.overview == null) }
        try {
            val o = repo.overview(); mutable.update { it.copy(overview = o, loadFailed = false) }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(loadFailed = it.overview == null) } }
        mutable.update { it.copy(loading = false) }
    }

    fun clearMessage() = mutable.update { it.copy(message = null) }
    fun prefill(euros: Int?) = mutable.update { it.copy(pendingEuros = euros) }
    /** Hands over the pending amount once, so reopening the page later starts empty. */
    fun takePrefill(): Int? = state.value.pendingEuros.also { mutable.update { s -> s.copy(pendingEuros = null) } }

    private fun say(m: SavingsMessage): Boolean { mutable.update { it.copy(message = m) }; return false }

    suspend fun moveIn(euros: Long, reason: String): Boolean {
        if (euros <= 0) return false
        val money = Money.eur(euros * 100)
        if (money.minorUnits > walletBalance().minorUnits) return say(SavingsMessage.WalletShort)
        if (frozen()) return say(SavingsMessage.OnHold)
        if (!confirm(reason)) return say(SavingsMessage.NotConfirmed)
        val a = attempt(SavingsDirection.Deposited, money)
        return try {
            val result = repo.moveIn(money, a.key)
            if (!result.settled) return fail(result.failure)
            if (!repo.movesWalletItself) try { wallet.debit(money, "savings-in-${a.key}") } catch (e: CancellationException) { throw e } catch (_: Exception) {
                // The wallet refused after Savings accepted: hand it straight back.
                runCatching { repo.moveOut(money, "${a.key}-undo") }
                attempt = null
                return say(SavingsMessage.WalletShort)
            }
            finish(); true
        } catch (e: CancellationException) { throw e } catch (_: Exception) { say(SavingsMessage.CouldNotReach) }
    }

    suspend fun moveOut(euros: Long, reason: String): Boolean {
        if (euros <= 0) return false
        val money = Money.eur(euros * 100)
        if (money.minorUnits > state.value.savingsBalance.minorUnits) return say(SavingsMessage.SavingsShort)
        if (!confirm(reason)) return say(SavingsMessage.NotConfirmed)
        val a = attempt(SavingsDirection.Withdrawn, money)
        return try {
            val result = repo.moveOut(money, a.key)
            if (!result.settled) return fail(result.failure)
            // Idempotent per reference, so repeating this after a hiccup never double-credits.
            if (!repo.movesWalletItself) runCatching { wallet.refund(money, "savings-out-${a.key}") }
            finish(); true
        } catch (e: CancellationException) { throw e } catch (_: Exception) { say(SavingsMessage.CouldNotReach) }
    }

    private fun attempt(direction: SavingsDirection, money: Money): Attempt {
        attempt?.let { if (it.direction == direction && it.money == money) return it }
        return Attempt(direction, money, UUID.randomUUID().toString()).also { attempt = it }
    }

    private suspend fun finish() {
        attempt = null
        val o = runCatching { repo.overview() }.getOrNull()
        mutable.update { it.copy(message = null, overview = o ?: it.overview) }
        reload()
    }

    /** A refusal is final for this attempt: the next try is a new move. */
    private fun fail(failure: SavingsFailure?): Boolean {
        attempt = null
        return say(when (failure) {
            SavingsFailure.InsufficientFunds -> SavingsMessage.SavingsShort
            SavingsFailure.PartnerUnavailable -> SavingsMessage.Busy
            SavingsFailure.Declined -> SavingsMessage.Declined
            SavingsFailure.Frozen -> SavingsMessage.OnHold
            else -> SavingsMessage.Other
        })
    }
}
