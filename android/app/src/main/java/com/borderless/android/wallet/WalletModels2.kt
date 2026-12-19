package com.borderless.android.wallet

import com.borderless.android.home.Money
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class WalletPhase { Editing, Processing, Done }

sealed interface TopUpLimit {
    data object None : TopUpLimit
    data class TooSmall(val minimum: Money) : TopUpLimit
    data class TooLarge(val maximum: Money) : TopUpLimit
}

data class AddMoneyReceipt(val credited: Money, val balance: Money, val reference: String, val method: TopUpMethod)

data class AddMoneyState(
    val currency: Currency,
    val method: TopUpMethod = TopUpMethod.Bank,
    val entry: AmountEntry = AmountEntry(),
    val phase: WalletPhase = WalletPhase.Editing,
    val failed: Boolean = false,
    val receipt: AddMoneyReceipt? = null,
) {
    val amount get() = entry.money(currency)
    val quote get() = amount?.let { TopUp.quote(it, method) }
    val limit: TopUpLimit get() {
        val a = amount ?: return TopUpLimit.None
        if (a.minorUnits < TopUp.minimum(currency)) return TopUpLimit.TooSmall(currency.money(TopUp.minimum(currency)))
        if (a.minorUnits > TopUp.maximum(currency)) return TopUpLimit.TooLarge(currency.money(TopUp.maximum(currency)))
        return TopUpLimit.None
    }
    val canSubmit get() = quote != null && limit == TopUpLimit.None && phase == WalletPhase.Editing
}

/**
 * Add money: pick a currency, an amount and how to pay; see every cost; confirm. The reference is kept until
 * the top-up lands, so a retry after a dropped connection can never credit twice (iOS `AddMoneyViewModel`).
 */
class AddMoneyModel(private val wallet: WalletRepository, private val scope: CoroutineScope, currency: Currency) {
    private val mutable = MutableStateFlow(AddMoneyState(currency))
    val state: StateFlow<AddMoneyState> = mutable.asStateFlow()
    val balances get() = wallet.balances
    private var reference: String? = null

    private fun edit(change: (AddMoneyState) -> AddMoneyState) { reference = null; mutable.update(change) }

    fun digit(d: Int) = edit { it.copy(entry = it.entry.digit(d)) }
    fun decimal() = edit { it.copy(entry = it.entry.decimal()) }
    fun delete() = edit { it.copy(entry = it.entry.delete()) }
    /** A quick amount: replaces whatever was typed with this whole number. */
    fun setAmount(whole: Int) = edit { it.copy(entry = AmountEntry().withWhole(whole)) }
    fun selectCurrency(c: Currency) = edit { it.copy(currency = c) }
    fun selectMethod(m: TopUpMethod) = edit { it.copy(method = m) }
    fun addMore() = mutable.update { it.copy(entry = AmountEntry(), failed = false, phase = WalletPhase.Editing, receipt = null) }

    fun submit() {
        val s = mutable.value
        val quote = s.quote ?: return
        if (!s.canSubmit) return
        val ref = reference ?: UUID.randomUUID().toString().also { reference = it }
        mutable.update { it.copy(failed = false, phase = WalletPhase.Processing) }
        scope.launch {
            try {
                wallet.credit(quote.credited, quote.method, ref)
                val balance = wallet.balances.value[s.currency] ?: 0
                reference = null
                mutable.update { it.copy(phase = WalletPhase.Done, receipt = AddMoneyReceipt(quote.credited, s.currency.money(balance), ref, quote.method)) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(failed = true, phase = WalletPhase.Editing) }
            }
        }
    }
}

data class ConvertState(
    val from: Currency,
    val to: Currency,
    val entry: AmountEntry = AmountEntry(),
    val phase: WalletPhase = WalletPhase.Editing,
    val failed: Boolean = false,
    val receipt: Pair<Conversion, String>? = null,
)

/** Convert: swap one of your balances for another at the mid-market rate, with the fee shown first (iOS `ConvertViewModel`). */
class ConvertModel(private val wallet: WalletRepository, private val scope: CoroutineScope, from: Currency) {
    private val mutable = MutableStateFlow(ConvertState(from, Currency.entries.first { it != from }))
    val state: StateFlow<ConvertState> = mutable.asStateFlow()
    val balances get() = wallet.balances
    private var reference: String? = null

    private fun held(c: Currency) = wallet.balances.value[c] ?: 0
    private fun edit(change: (ConvertState) -> ConvertState) { reference = null; mutable.update(change) }

    /** Currencies you hold something in, the only ones you can convert from. */
    fun sources() = wallet.balances.value.filter { it.value > 0 }.keys.toList()
    fun targets(s: ConvertState) = Currency.entries.filter { it != s.from }
    fun balanceOf(c: Currency) = held(c)
    fun amount(s: ConvertState) = s.entry.money(s.from)
    fun conversion(s: ConvertState) = amount(s)?.let { Exchange.compute(it, s.to) }
    fun isTooSmall(s: ConvertState) = amount(s)?.let { it.minorUnits < s.from.minimumSendMinor } ?: false
    fun isOverBalance(s: ConvertState) = (amount(s)?.minorUnits ?: 0) > held(s.from)
    fun canSwap(s: ConvertState) = held(s.to) > 0 && s.phase == WalletPhase.Editing
    fun canSubmit(s: ConvertState) = amount(s) != null && !isTooSmall(s) && !isOverBalance(s) && s.phase == WalletPhase.Editing

    fun selectFrom(c: Currency) = edit { s -> if (c == s.from) s else s.copy(from = c, to = if (s.to == c) s.from else s.to) }
    fun selectTo(c: Currency) = edit { s -> if (c == s.from) s else s.copy(to = c) }
    fun swap() { if (canSwap(mutable.value)) edit { it.copy(from = it.to, to = it.from) } }
    fun digit(d: Int) = edit { it.copy(entry = it.entry.digit(d)) }
    fun decimal() = edit { it.copy(entry = it.entry.decimal()) }
    fun delete() = edit { it.copy(entry = it.entry.delete()) }
    fun convertMore() = mutable.update { it.copy(entry = AmountEntry(), failed = false, phase = WalletPhase.Editing, receipt = null) }

    fun submit() {
        val s = mutable.value
        val conversion = conversion(s) ?: return
        if (!canSubmit(s)) return
        val ref = reference ?: UUID.randomUUID().toString().also { reference = it }
        mutable.update { it.copy(failed = false, phase = WalletPhase.Processing) }
        scope.launch {
            try {
                wallet.convert(conversion.from, conversion.to, ref)
                reference = null
                mutable.update { it.copy(phase = WalletPhase.Done, receipt = conversion to ref) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(failed = true, phase = WalletPhase.Editing) }
            }
        }
    }
}
