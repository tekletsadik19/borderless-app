package com.borderless.android.bills

import com.borderless.android.home.Money
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDateTime
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class BillCategory { School, Medical, Utilities, Airtime, Voucher }

/** Something a sender can pay directly (iOS `Biller`). [referenceLabel] is what the biller calls the number to enter. */
data class Biller(val id: String, val name: String, val category: BillCategory, val referenceLabel: String)

/** What the sender pays in their own currency for an amount in birr. */
data class BillQuote(val amount: Money, val fee: Money, val pay: Money)

data class BillReceipt(val id: String, val billerName: String, val category: BillCategory, val reference: String, val confirmedName: String, val amount: Money, val paid: Money, val date: LocalDateTime, val voucherCode: String?)

enum class BillError { ReferenceNotFound, AmountTooSmall, AccountFrozen }
class BillException(val error: BillError) : Exception()

interface BillPayRepository {
    suspend fun billers(): List<Biller>
    /** The name the biller has on file for [reference], shown before anything is paid. */
    suspend fun confirmName(biller: Biller, reference: String): String
    /** What the amount costs in the sender's currency, from the service (the client never computes a fee). */
    suspend fun quote(amount: Money, from: Currency): BillQuote
    /** True when the service takes the money from the wallet itself, so the app must not debit or refund it too. */
    val movesWalletItself: Boolean get() = false
    /** Idempotent per [key]. */
    suspend fun pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String): BillReceipt
}

/** Simulated bill pay (iOS `StubBillPayClient`). */
class PreviewBillPayRepository(private val pause: Long = 400) : BillPayRepository {
    companion object {
        const val FEE_RATE = 0.01
        const val MINIMUM_BIRR = 5_000L
        val directory = listOf(
            Biller("aais", "Addis Ababa International School", BillCategory.School, "Student ID"),
            Biller("bole-academy", "Bole Academy", BillCategory.School, "Student ID"),
            Biller("black-lion", "Black Lion Hospital", BillCategory.Medical, "Patient card number"),
            Biller("st-paul", "St. Paul's Hospital", BillCategory.Medical, "Patient card number"),
            Biller("eeu", "Ethiopian Electric Utility", BillCategory.Utilities, "Contract number"),
            Biller("aawsa", "Addis Ababa Water", BillCategory.Utilities, "Customer number"),
            Biller("ethio-telecom", "Ethio telecom airtime", BillCategory.Airtime, "Phone number"),
            Biller("shoa-voucher", "Shoa Supermarket gift voucher", BillCategory.Voucher, "Their phone number"),
        )
        private val names = listOf("Abebe K.", "Tigist M.", "Yonas B.", "Selamawit G.", "Dawit A.", "Meron T.")
        fun voucherCode(key: String): String {
            val text = key.fold(0xcbf29ce484222325uL) { h, ch -> (h xor ch.code.toULong()) * 0x100000001b3uL }.toString(36).uppercase().padEnd(8, '0')
            return "BL-${text.take(4)}-${text.drop(4).take(4)}"
        }
    }

    private val receipts = mutableMapOf<String, BillReceipt>()
    var frozen = false

    override suspend fun billers() = directory

    override suspend fun confirmName(biller: Biller, reference: String): String {
        delay(pause)
        val digits = reference.filter(Char::isDigit)
        if (digits.length < 6) throw BillException(BillError.ReferenceNotFound)
        return names[digits.sumOf { it.digitToInt() } % names.size]
    }

    override suspend fun quote(amount: Money, from: Currency): BillQuote {
        val base = Math.ceil(amount.minorUnits / from.etbRate).toLong()
        val fee = Math.ceil(base * FEE_RATE).toLong()
        return BillQuote(amount, from.money(fee), from.money(base + fee))
    }

    override suspend fun pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String): BillReceipt {
        receipts[key]?.let { return it }
        if (frozen) throw BillException(BillError.AccountFrozen)
        if (quote.amount.minorUnits < MINIMUM_BIRR) throw BillException(BillError.AmountTooSmall)
        delay(pause * 2)
        val code = if (biller.category == BillCategory.Voucher) voucherCode(key) else null
        return BillReceipt("bill-${key.take(8)}", biller.name, biller.category, reference, confirmedName, quote.amount, quote.pay, LocalDateTime.now(), code).also { receipts[key] = it }
    }
}

enum class BillPhase { Directory, Reference, Amount, Paying, Receipt, Failed }
enum class BillMessage { CouldNotTake, NotThrough }

data class BillState(
    val phase: BillPhase = BillPhase.Directory,
    val billers: List<Biller> = emptyList(),
    val biller: Biller? = null,
    val confirmedName: String? = null,
    val checking: Boolean = false,
    val referenceError: Boolean = false,
    val message: BillMessage? = null,
    val search: String = "",
    val category: BillCategory? = null,
    val reference: String = "",
    val amountText: String = "",
    val receipt: BillReceipt? = null,
    /** The server's price for [amount], once it has answered. */
    val quote: BillQuote? = null,
) {
    val categories get() = BillCategory.entries.filter { c -> billers.any { it.category == c } }
    val visible get() = billers.filter { (category == null || it.category == category) && (search.isBlank() || it.name.contains(search.trim(), ignoreCase = true)) }
    val amount get() = Money((amountText.toLongOrNull() ?: 0) * 100, "ETB")
    val isVoucher get() = biller?.category == BillCategory.Voucher
}

class BillPayModel(private val repo: BillPayRepository, private val wallet: WalletRepository, val balance: Long, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(BillState())
    val state: StateFlow<BillState> = mutable.asStateFlow()
    private var key = UUID.randomUUID().toString()
    private val currency = Currency.EUR

    fun load() { scope.launch { val b = try { repo.billers() } catch (e: CancellationException) { throw e } catch (_: Exception) { emptyList() }; mutable.update { it.copy(billers = b) } } }

    fun setSearch(text: String) = mutable.update { it.copy(search = text) }
    fun setCategory(c: BillCategory?) = mutable.update { it.copy(category = c) }
    fun setReference(text: String) = mutable.update { it.copy(reference = text.filter(Char::isDigit).take(20), confirmedName = null, referenceError = false) }
    private var quoting: kotlinx.coroutines.Job? = null
    fun setAmount(text: String) {
        mutable.update { it.copy(amountText = text.filter(Char::isDigit).take(6), quote = null) }
        quoting?.cancel()
        val amount = state.value.amount
        if (amount.minorUnits <= 0) return
        quoting = scope.launch {
            kotlinx.coroutines.delay(250)
            val q = try { repo.quote(amount, currency) } catch (e: CancellationException) { throw e } catch (_: Exception) { null }
            mutable.update { if (it.amount == amount) it.copy(quote = q) else it }
        }
    }

    fun choose(b: Biller) = mutable.update { it.copy(biller = b, reference = "", confirmedName = null, referenceError = false, phase = BillPhase.Reference) }

    fun back() = mutable.update {
        when (it.phase) { BillPhase.Amount -> it.copy(phase = BillPhase.Reference); BillPhase.Reference, BillPhase.Failed -> it.copy(phase = BillPhase.Directory); else -> it }
    }

    /** The biller's own name for the account shows before any money moves. */
    fun confirmReference() {
        val s = state.value; val biller = s.biller ?: return
        mutable.update { it.copy(checking = true, referenceError = false) }
        scope.launch {
            val name = try { repo.confirmName(biller, s.reference) } catch (e: CancellationException) { throw e } catch (_: Exception) { null }
            mutable.update { it.copy(confirmedName = name, referenceError = name == null, checking = false) }
        }
    }

    fun continueToAmount() = mutable.update { if (it.confirmedName != null) it.copy(phase = BillPhase.Amount) else it }

    /** The server's quote for the amount typed, or an empty one while it is still on its way. */
    fun quote(s: BillState = state.value) = s.quote ?: BillQuote(s.amount, currency.money(0), currency.money(0))
    fun canPay(s: BillState = state.value) = s.amount.minorUnits >= PreviewBillPayRepository.MINIMUM_BIRR && s.quote != null && s.quote.pay.minorUnits <= balance

    fun pay() {
        val s = state.value
        val biller = s.biller ?: return; val name = s.confirmedName ?: return
        if (!canPay(s)) return
        val quote = quote(s)
        mutable.update { it.copy(phase = BillPhase.Paying) }
        scope.launch {
            if (!repo.movesWalletItself) try { wallet.debit(quote.pay, "bill-$key") } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(message = BillMessage.CouldNotTake, phase = BillPhase.Failed) }; return@launch
            }
            try {
                val receipt = repo.pay(biller, s.reference, name, quote, key)
                mutable.update { it.copy(receipt = receipt, phase = BillPhase.Receipt) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                if (!repo.movesWalletItself) runCatching { wallet.refund(quote.pay, "bill-$key-back") }
                key = UUID.randomUUID().toString()
                mutable.update { it.copy(message = BillMessage.NotThrough, phase = BillPhase.Failed) }
            }
        }
    }
}
