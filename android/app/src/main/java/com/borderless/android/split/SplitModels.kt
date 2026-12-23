package com.borderless.android.split

import com.borderless.android.home.Money
import com.borderless.android.send.Recipient
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.math.BigDecimal
import java.math.RoundingMode
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

object SplitCalculator {
    /** Divides [total] by [weights] so the parts add up to it exactly; leftovers go to the largest remainders (iOS `SplitCalculator`). */
    fun divide(total: Long, weights: List<Int>): List<Long> {
        val sum = weights.sum()
        if (sum <= 0 || total <= 0) return weights.map { 0L }
        val exact = weights.map { total.toDouble() * it / sum }
        val parts = exact.map { Math.floor(it).toLong() }.toMutableList()
        var left = total - parts.sum()
        for (i in exact.indices.sortedByDescending { exact[it] - parts[it] }) { if (left <= 0) break; parts[i]++; left-- }
        return parts
    }
}

/** One person's part, priced on its own. Preview pricing only; the real fee and rate come from the quote service. */
data class SplitShare(val recipientId: String, val recipientName: String, val send: Money) {
    val fee: Money = Money(BigDecimal(send.minorUnits).multiply(BigDecimal("0.015")).setScale(0, RoundingMode.HALF_UP).toLong(), send.currency)
    val receive: Money = Money(Math.round((send.minorUnits - fee.minorUnits) * (Currency.of(send.currency)?.etbRate ?: 165.0)), "ETB")
}

data class SplitPlan(val total: Money, val shares: List<SplitShare>) {
    val isBalanced get() = shares.sumOf { it.send.minorUnits } == total.minorUnits
    val totalFee get() = Money(shares.sumOf { it.fee.minorUnits }, total.currency)
    val totalReceive get() = Money(shares.sumOf { it.receive.minorUnits }, "ETB")
    val canConfirm get() = isBalanced && shares.size >= 2 && shares.all { it.send.minorUnits >= (Currency.of(total.currency)?.minimumSendMinor ?: 500) }

    companion object {
        fun make(total: Money, people: List<Pair<String, String>>, weights: List<Int>): SplitPlan {
            val parts = SplitCalculator.divide(total.minorUnits, weights)
            return SplitPlan(total, people.zip(parts).map { (p, part) -> SplitShare(p.first, p.second, Money(part, total.currency)) })
        }
    }
}

data class SplitShareResult(val share: SplitShare, val failed: Boolean)
data class SplitOutcome(val id: String, val results: List<SplitShareResult>) {
    val failedCount get() = results.count { it.failed }
    val refunded get() = Money(results.filter { it.failed }.sumOf { it.share.send.minorUnits }, results.firstOrNull()?.share?.send?.currency ?: "EUR")
}

class SplitException : Exception()

interface SplitRepository {
    /** One quote and lock for all shares; idempotent per [key]. */
    suspend fun send(plan: SplitPlan, key: String): SplitOutcome
}

/** Simulated split (iOS `StubSplitClient`): [failing] names recipients whose payout is rejected. */
class PreviewSplitRepository(private val failing: Set<String> = emptySet(), private val pause: Long = 900) : SplitRepository {
    private val done = mutableMapOf<String, SplitOutcome>()
    override suspend fun send(plan: SplitPlan, key: String): SplitOutcome {
        done[key]?.let { return it }
        if (!plan.isBalanced) throw SplitException()
        delay(pause)
        return SplitOutcome("split-${key.take(8)}", plan.shares.map { SplitShareResult(it, it.recipientId in failing) }).also { done[key] = it }
    }
}

enum class SplitMode { Percent, Amount }
enum class SplitPhase { Setup, Review, Sending, Done, Failed }

data class SplitState(
    val phase: SplitPhase = SplitPhase.Setup,
    val selected: List<String> = emptyList(),
    val mode: SplitMode = SplitMode.Percent,
    val totalText: String = "",
    val entries: Map<String, Int> = emptyMap(),
    val outcome: SplitOutcome? = null,
)

class SplitModel(
    private val repo: SplitRepository,
    private val wallet: WalletRepository,
    val recipients: List<Recipient>,
    private val scope: CoroutineScope,
) {
    private val key = UUID.randomUUID().toString()
    private val mutable = MutableStateFlow(SplitState())
    val state: StateFlow<SplitState> = mutable.asStateFlow()

    private fun total(s: SplitState) = Money.eur((s.totalText.toLongOrNull() ?: 0) * 100)

    private fun evenSplit(s: SplitState): SplitState {
        if (s.selected.isEmpty()) return s
        val whole = if (s.mode == SplitMode.Percent) 100L else maxOf(total(s).minorUnits / 100, 0)
        val parts = SplitCalculator.divide(whole, s.selected.map { 1 })
        return s.copy(entries = s.entries + s.selected.zip(parts.map { it.toInt() }))
    }

    fun toggle(r: Recipient) = mutable.update { s ->
        val on = r.id in s.selected
        evenSplit(s.copy(selected = if (on) s.selected - r.id else s.selected + r.id, entries = if (on) s.entries - r.id else s.entries))
    }
    fun setMode(m: SplitMode) = mutable.update { evenSplit(it.copy(mode = m)) }
    fun setTotal(text: String) = mutable.update { s ->
        val next = s.copy(totalText = text.filter(Char::isDigit).take(5))
        if (next.mode == SplitMode.Amount) evenSplit(next) else next
    }
    fun setEntry(id: String, text: String) = mutable.update { it.copy(entries = it.entries + (id to (text.filter(Char::isDigit).take(5).toIntOrNull() ?: 0))) }

    fun plan(s: SplitState = state.value): SplitPlan {
        val people = s.selected.mapNotNull { id -> recipients.firstOrNull { it.id == id }?.let { it.id to it.displayName } }
        val weights = people.map { s.entries[it.first] ?: 0 }
        return when (s.mode) {
            SplitMode.Percent -> SplitPlan.make(total(s), people, weights)
            // Typed amounts are used as they are, so a mismatch shows as "left to assign".
            SplitMode.Amount -> SplitPlan(total(s), people.zip(weights).map { (p, w) -> SplitShare(p.first, p.second, Money.eur(w * 100L)) })
        }
    }

    /** Percent mode: how much of the 100% is still unassigned. Amount mode: euros. */
    fun leftToAssign(s: SplitState = state.value): Int {
        val assigned = s.selected.sumOf { s.entries[it] ?: 0 }
        return if (s.mode == SplitMode.Percent) 100 - assigned else (total(s).minorUnits / 100).toInt() - assigned
    }

    fun canReview(s: SplitState = state.value): Boolean {
        val p = plan(s)
        return total(s).minorUnits > 0 && leftToAssign(s) == 0 && p.canConfirm && (s.mode == SplitMode.Amount || p.isBalanced)
    }

    fun review() { if (canReview()) mutable.update { it.copy(phase = SplitPhase.Review) } }
    fun back() = mutable.update { it.copy(phase = SplitPhase.Setup) }

    /** One debit for the whole amount, then each failed share is returned on its own. */
    fun confirm() {
        if (state.value.phase != SplitPhase.Review) return
        val plan = plan()
        mutable.update { it.copy(phase = SplitPhase.Sending) }
        scope.launch {
            var debited = false
            try {
                wallet.debit(plan.total, "split-$key")
                debited = true
                val outcome = repo.send(plan, key)
                for (r in outcome.results.filter { it.failed }) runCatching { wallet.refund(r.share.send, "split-$key-${r.share.recipientId}") }
                mutable.update { it.copy(phase = SplitPhase.Done, outcome = outcome) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                if (debited) runCatching { wallet.refund(plan.total, "split-$key-all") }
                mutable.update { it.copy(phase = SplitPhase.Failed) }
            }
        }
    }
}
