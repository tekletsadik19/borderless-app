package com.borderless.android.send

import com.borderless.android.home.Money
import java.math.BigDecimal
import java.math.RoundingMode
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.launch

enum class SendStep { Amount, Recipients, Review, Tracking }

/**
 * Everything the Send flow renders, changed only by [reduce].
 * amount -> recipient -> review (purpose, rate locked 15 min) -> tracking.
 */
data class SendState(
    val step: SendStep = SendStep.Amount,
    val currency: String = "EUR",
    /** What the wallet holds in [currency], in minor units. The server still decides at payment time. */
    val balanceMinor: Long = 0,
    /** Every balance the wallet holds by currency code, for the source menu (iOS `sourceCurrencies`). */
    val balances: Map<String, Long> = emptyMap(),
    val amountText: String = "",
    val quote: Quote? = null,
    val quoteSeq: Int = 0,
    val isQuoting: Boolean = false,
    val recipients: List<Recipient> = emptyList(),
    val recipientsLoaded: Boolean = false,
    val isLoadingRecipients: Boolean = false,
    val selected: Recipient? = null,
    /** Chosen on Home: Continue skips the list and locks the rate for them. */
    val preferred: Recipient? = null,
    val purpose: TransferPurpose? = null,
    val sentBefore: Set<String> = emptySet(),
    val acknowledgedRisk: Boolean = false,
    val lockedQuote: Quote? = null,
    val lockedAtMillis: Long = 0,
    val idempotencyKey: String = "",
    val transfer: Transfer? = null,
    val isBusy: Boolean = false,
    val error: SendError? = null,
) {
    /** The typed amount in minor units, or null when empty. */
    val sendMinor: Long?
        get() {
            if (amountText.isEmpty()) return null
            val cents = BigDecimal(amountText).movePointRight(2).setScale(0, RoundingMode.HALF_UP).toLong()
            return cents.takeIf { it > 0 }
        }
    /** Where the money can come from: EUR, plus any balance held. */
    val sourceCurrencies: List<String> get() = listOf("EUR") + balances.filter { (code, minor) -> minor > 0 && code != "EUR" }.keys

    val sendMoney get() = sendMinor?.let { Money(it, currency) }
    val isAmountValid get() = (sendMinor ?: 0) >= MIN_MINOR

    /** The server pays every transfer from the wallet, so the balance has to cover it. */
    val canFund get() = balanceMinor > 0 && balanceMinor >= (sendMinor ?: 0)
    val canContinueFromAmount get() = isAmountValid && quote?.send == sendMoney && !isQuoting && canFund

    enum class Risk { FirstTime, Large }

    val riskReasons: List<Risk>
        get() {
            val r = selected ?: return emptyList()
            val amount = (lockedQuote ?: quote)?.send ?: return emptyList()
            return buildList {
                if (r.displayName !in sentBefore) add(Risk.FirstTime)
                val euros = amount.minorUnits * (com.borderless.android.wallet.Currency.of(amount.currency)?.etbRate ?: 165.0) / 165.0
                if (euros >= LARGE_MINOR) add(Risk.Large)
            }
        }

    val canConfirm get() = purpose != null && (riskReasons.isEmpty() || acknowledgedRisk)

    fun lockRemainingSeconds(nowMillis: Long): Long {
        val locked = lockedQuote ?: return 0
        return maxOf(0, locked.validForSeconds - (nowMillis - lockedAtMillis) / 1000)
    }

    companion object {
        const val MAX_INTEGER_DIGITS = 5
        const val MIN_MINOR = 100L
        /** €1,000: above this the sender gets a second look. */
        const val LARGE_MINOR = 100_000L
    }
}

sealed interface SendAction {
    data class Digit(val d: Int) : SendAction
    data object Decimal : SendAction
    data object Delete : SendAction
    data class QuoteLoaded(val result: Result<Quote>, val seq: Int) : SendAction
    data object ContinueFromAmount : SendAction
    /** The sender picked another balance to send from; the amount starts over. */
    data class SourceSelected(val code: String) : SendAction
    data class Prefer(val recipient: Recipient?) : SendAction
    data class RecipientsLoaded(val result: Result<List<Recipient>>) : SendAction
    data class Select(val recipient: Recipient) : SendAction
    data class RateLocked(val result: Result<Quote>, val atMillis: Long) : SendAction
    data class PurposeSelected(val purpose: TransferPurpose) : SendAction
    data class AcknowledgeRisk(val value: Boolean) : SendAction
    data object Confirm : SendAction
    data class TransferCreated(val result: Result<Transfer>) : SendAction
    data class TransferUpdated(val transfer: Transfer) : SendAction
    data object CancelTransfer : SendAction
    data class TransferCancelled(val result: Result<Transfer>) : SendAction
    data object Back : SendAction
}

sealed interface SendEffect {
    data class FetchQuote(val send: Money, val seq: Int) : SendEffect
    data object LoadRecipients : SendEffect
    data class LockRate(val quoteId: String) : SendEffect
    data class Create(val key: String, val quote: Quote, val recipient: Recipient, val purpose: TransferPurpose) : SendEffect
    data class Cancel(val transfer: Transfer) : SendEffect
    data class Track(val transfer: Transfer) : SendEffect
}

private fun errorOf(t: Throwable): SendError = (t as? SendException)?.error ?: SendError.Network

/** Pure: the same state and action always give the same result, so it can be unit-tested without a device. */
fun reduce(s: SendState, a: SendAction, newKey: () -> String = { UUID.randomUUID().toString() }): Pair<SendState, SendEffect?> = when (a) {
    is SendAction.Digit -> if (s.step != SendStep.Amount || s.isBusy) s to null else editAmount(s) { t ->
        val parts = t.split('.')
        when {
            parts.size == 2 -> if (parts[1].length < 2) t + a.d else t
            t == "0" -> a.d.toString()
            t.length < SendState.MAX_INTEGER_DIGITS -> t + a.d
            else -> t
        }
    }
    SendAction.Decimal -> if (s.step != SendStep.Amount) s to null else editAmount(s) { t -> if ('.' in t) t else if (t.isEmpty()) "0." else "$t." }
    SendAction.Delete -> if (s.step != SendStep.Amount) s to null else editAmount(s) { it.dropLast(1) }

    is SendAction.QuoteLoaded ->
        if (a.seq != s.quoteSeq) s to null
        else a.result.fold(
            { s.copy(isQuoting = false, quote = it, error = null) to null },
            { s.copy(isQuoting = false, quote = null, error = if (errorOf(it) == SendError.AmountTooSmall) SendError.AmountTooSmall else SendError.Network) to null },
        )

    SendAction.ContinueFromAmount -> when {
        s.step != SendStep.Amount || !s.canContinueFromAmount -> s to null
        s.preferred != null -> lock(s.copy(step = SendStep.Recipients, error = null), s.preferred, newKey)
        s.recipientsLoaded -> s.copy(step = SendStep.Recipients, error = null) to null
        else -> s.copy(step = SendStep.Recipients, error = null, isLoadingRecipients = true) to SendEffect.LoadRecipients
    }

    is SendAction.Prefer -> if (s.step == SendStep.Amount) s.copy(preferred = a.recipient) to null else s to null

    is SendAction.RecipientsLoaded -> a.result.fold(
        { s.copy(isLoadingRecipients = false, recipientsLoaded = true, recipients = it) to null },
        { s.copy(isLoadingRecipients = false, error = SendError.Network) to null },
    )

    is SendAction.Select -> lock(s, a.recipient, newKey)

    is SendAction.RateLocked -> a.result.fold(
        { s.copy(isBusy = false, lockedQuote = it, lockedAtMillis = a.atMillis, acknowledgedRisk = false, step = SendStep.Review) to null },
        { err ->
            // The rate lapsed: go back to the amount and fetch a fresh one for the same figure.
            val reset = s.copy(isBusy = false, selected = null, step = SendStep.Amount, quote = null,
                error = if (errorOf(err) == SendError.QuoteExpired) SendError.QuoteExpired else SendError.Network)
            val send = reset.sendMoney
            if (send != null && reset.isAmountValid) {
                reset.copy(quoteSeq = s.quoteSeq + 1, isQuoting = true) to SendEffect.FetchQuote(send, s.quoteSeq + 1)
            } else reset to null
        },
    )

    is SendAction.PurposeSelected -> if (s.step == SendStep.Review) s.copy(purpose = a.purpose) to null else s to null
    is SendAction.AcknowledgeRisk -> if (s.step == SendStep.Review) s.copy(acknowledgedRisk = a.value) to null else s to null

    SendAction.Confirm -> {
        val q = s.lockedQuote; val r = s.selected; val p = s.purpose
        if (s.step != SendStep.Review || s.isBusy || !s.canConfirm || q == null || r == null || p == null) s to null
        else s.copy(isBusy = true, error = null) to SendEffect.Create(s.idempotencyKey, q, r, p)
    }

    is SendAction.TransferCreated -> a.result.fold(
        { s.copy(isBusy = false, transfer = it, step = SendStep.Tracking) to SendEffect.Track(it) },
        { s.copy(isBusy = false, error = if (errorOf(it) == SendError.QuoteExpired) SendError.QuoteExpired else SendError.Network) to null },
    )

    is SendAction.TransferUpdated ->
        if (s.transfer?.id != a.transfer.id) s to null
        else s.copy(transfer = a.transfer, sentBefore = if (a.transfer.status == TransferStatus.Delivered) s.sentBefore + a.transfer.recipientName else s.sentBefore) to null

    SendAction.CancelTransfer -> {
        val t = s.transfer
        if (s.step != SendStep.Tracking || s.isBusy || t == null || !t.status.canCancel) s to null
        else s.copy(isBusy = true, error = null) to SendEffect.Cancel(t)
    }
    is SendAction.TransferCancelled -> a.result.fold(
        { s.copy(isBusy = false, transfer = it) to null },
        { s.copy(isBusy = false, error = if (errorOf(it) == SendError.CancelTooLate) SendError.CancelTooLate else SendError.Network) to null },
    )

    is SendAction.SourceSelected -> if (s.step != SendStep.Amount || s.isBusy || a.code == s.currency || a.code !in s.sourceCurrencies) s to null
    else s.copy(currency = a.code, balanceMinor = s.balances[a.code] ?: 0, amountText = "", quote = null, isQuoting = false, error = null, quoteSeq = s.quoteSeq + 1) to null

    SendAction.Back -> when {
        s.isBusy -> s to null
        s.step == SendStep.Recipients -> s.copy(step = SendStep.Amount, error = null) to null
        s.step == SendStep.Review -> s.copy(step = SendStep.Recipients, selected = null, lockedQuote = null, acknowledgedRisk = false, error = null) to null
        else -> s to null
    }
}

private fun editAmount(s: SendState, edit: (String) -> String): Pair<SendState, SendEffect?> {
    val updated = edit(s.amountText)
    if (updated == s.amountText) return s to null
    val next = s.copy(amountText = updated, error = null, quoteSeq = s.quoteSeq + 1)
    val send = next.sendMoney
    if (send == null || !next.isAmountValid) {
        return next.copy(quote = null, isQuoting = false, error = if (send == null) null else SendError.AmountTooSmall) to null
    }
    return next.copy(isQuoting = true) to SendEffect.FetchQuote(send, next.quoteSeq)
}

private fun lock(s: SendState, r: Recipient, newKey: () -> String): Pair<SendState, SendEffect?> {
    val q = s.quote
    if (s.step != SendStep.Recipients || s.isBusy || q == null) return s to null
    return s.copy(selected = r, idempotencyKey = newKey(), isBusy = true, error = null) to SendEffect.LockRate(q.id)
}

/** Owns the state and runs the effects. The screen only reads [state] and calls [send]. */
class SendMvi(
    private val repo: SendRepository,
    private val scope: CoroutineScope,
    balanceMinor: Long,
    balances: Map<String, Long> = mapOf("EUR" to balanceMinor),
    sentBefore: Set<String> = emptySet(),
    preferred: Recipient? = null,
    private val now: () -> Long = System::currentTimeMillis,
    /** Best effort, after a transfer is created: Chat Pay posts a card into the thread (iOS `postTransferCard`). */
    private val onCreated: suspend (Transfer, Recipient) -> Unit = { _, _ -> },
) {
    private val _state = MutableStateFlow(SendState(balanceMinor = balanceMinor, balances = balances, sentBefore = sentBefore, preferred = preferred))
    val state: StateFlow<SendState> = _state.asStateFlow()

    fun send(action: SendAction) {
        val (next, effect) = reduce(_state.value, action)
        _state.value = next
        effect?.let(::run)
    }

    private fun run(e: SendEffect) {
        when (e) {
            is SendEffect.FetchQuote -> scope.launch { send(SendAction.QuoteLoaded(attempt { repo.quote(e.send) }, e.seq)) }
            SendEffect.LoadRecipients -> scope.launch { send(SendAction.RecipientsLoaded(attempt { repo.recipients() })) }
            is SendEffect.LockRate -> scope.launch { send(SendAction.RateLocked(attempt { repo.lockRate(e.quoteId) }, now())) }
            is SendEffect.Create -> scope.launch {
                val result = attempt { repo.createTransfer(e.key, e.quote, e.recipient, e.purpose) }
                send(SendAction.TransferCreated(result))
                result.getOrNull()?.let { runCatching { onCreated(it, e.recipient) } }
            }
            is SendEffect.Cancel -> scope.launch { send(SendAction.TransferCancelled(attempt { repo.cancel(e.transfer) })) }
            is SendEffect.Track -> scope.launch { repo.track(e.transfer).catch { }.collect { send(SendAction.TransferUpdated(it)) } }
        }
    }
}

/** Like `runCatching`, but a cancelled scope stays cancelled instead of arriving as a failed [Result]. */
internal suspend inline fun <T> attempt(block: () -> T): Result<T> = try {
    Result.success(block())
} catch (e: kotlinx.coroutines.CancellationException) {
    throw e
} catch (e: Throwable) {
    Result.failure(e)
}
