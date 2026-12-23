package com.borderless.android.card

import com.borderless.android.home.Money
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDate
import java.time.LocalDateTime
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A virtual Borderless card that spends from one wallet balance (iOS `BorderlessCard`). */
data class BorderlessCard(val id: String, val last4: String, val expiryMonth: Int, val expiryYear: Int, val currency: Currency, val isFrozen: Boolean)

/** One authorization, always a debit against the card's balance. */
data class CardTransaction(val id: String, val merchant: String, val money: Money, val date: LocalDateTime)

enum class CardError { NotIssued, Frozen, InsufficientFunds }
class CardException(val error: CardError) : Exception()

interface CardRepository {
    suspend fun card(): BorderlessCard?
    suspend fun issue(currency: Currency): BorderlessCard
    suspend fun setFrozen(frozen: Boolean): BorderlessCard
    suspend fun transactions(): List<CardTransaction>
}

/** Simulated card (iOS `StubCardClient`): a purchase really debits the wallet balance the card spends from. */
class PreviewCardRepository(private val wallet: WalletRepository, private val today: () -> LocalDate = LocalDate::now) : CardRepository {
    private var issued: BorderlessCard? = null
    private val ledger = mutableListOf<CardTransaction>()

    override suspend fun card() = issued

    override suspend fun issue(currency: Currency): BorderlessCard = issued ?: BorderlessCard(
        UUID.randomUUID().toString(), "%04d".format((0..9999).random()), today().monthValue, today().year + 3, currency, false,
    ).also { issued = it }

    override suspend fun setFrozen(frozen: Boolean): BorderlessCard {
        val card = issued ?: throw CardException(CardError.NotIssued)
        return card.copy(isFrozen = frozen).also { issued = it }
    }

    override suspend fun transactions(): List<CardTransaction> = ledger.toList()

    /** The stand-in for an authorization arriving over the card network. */
    suspend fun simulatePurchase(merchant: String, amount: Money): CardTransaction {
        val card = issued ?: throw CardException(CardError.NotIssued)
        if (card.isFrozen) throw CardException(CardError.Frozen)
        val id = UUID.randomUUID().toString()
        try { wallet.debit(amount, id) } catch (e: CancellationException) { throw e } catch (_: Exception) { throw CardException(CardError.InsufficientFunds) }
        return CardTransaction(id, merchant, amount, LocalDateTime.now()).also { ledger.add(0, it) }
    }
}

data class CardState(val card: BorderlessCard? = null, val transactions: List<CardTransaction> = emptyList(), val loading: Boolean = true, val failed: Boolean = false)

class CardModel(
    private val repo: CardRepository,
    private val defaultCurrency: () -> Currency,
    private val scope: CoroutineScope,
    private val pick: (List<String>) -> String = { it.random() },
    private val amount: () -> Long = { (300L..4_500L).random() },
) {
    private val mutable = MutableStateFlow(CardState())
    val state: StateFlow<CardState> = mutable.asStateFlow()

    companion object { val demoMerchants = listOf("Café Nord", "Metro transit", "Grocery market", "Pharmacy", "Coffee roastery") }

    fun load() = run { mutable.update { it.copy(loading = true, failed = false) }; refresh() }

    fun issue() = run { mutable.update { it.copy(loading = true, failed = false) }; scope.launch { mutable.update { it.copy(card = repo.issue(defaultCurrency()), loading = false) } } }

    fun setFrozen(frozen: Boolean) { scope.launch { guard { val c = repo.setFrozen(frozen); mutable.update { it.copy(card = c) } } } }

    fun simulatePurchase() {
        val card = mutable.value.card ?: return
        val preview = repo as? PreviewCardRepository ?: return
        scope.launch {
            guard { preview.simulatePurchase(pick(demoMerchants), Money(amount(), card.currency.code)); mutable.update { it.copy(transactions = repo.transactions()) } }
        }
    }

    private fun refresh() { scope.launch { guard { val c = repo.card(); val t = repo.transactions(); mutable.update { it.copy(card = c, transactions = t) } }; mutable.update { it.copy(loading = false) } } }

    private suspend fun guard(block: suspend () -> Unit) {
        try { block() } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(failed = true) } }
    }
}
