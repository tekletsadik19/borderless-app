package com.borderless.android.send

import com.borderless.android.home.Money
import com.borderless.android.R
import androidx.annotation.StringRes
import java.math.BigDecimal
import java.math.RoundingMode
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow

/** What the server quoted. The client only displays these; it never computes a fee, rate or payout. */
data class Quote(
    val id: String,
    val send: Money,
    val fee: Money,
    val rate: BigDecimal,
    val receive: Money,
    val validForSeconds: Int,
)

data class Recipient(
    val id: String,
    val displayName: String,
    val resolvedName: String,
    val rail: PayoutRail,
    val accountReference: String,
) {
    val initials get() = displayName.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

    /** "telebirr •••3344": enough to recognise, not enough to leak. */
    val maskedAccount get() = CashPickupLocation.fromId(accountReference).takeIf { rail == PayoutRail.CashPickup }?.let { "${rail.label} · ${it.label}" }
            ?: "${rail.label} •••${accountReference.takeLast(4)}"
}

enum class TransferPurpose(@StringRes val title: Int, @StringRes val example: Int) {
    Family(R.string.family_support, R.string.purpose_example_family), Education(R.string.school_fees, R.string.purpose_example_education), Medical(R.string.medical, R.string.purpose_example_medical), Housing(R.string.housing, R.string.purpose_example_housing),
    Gift(R.string.a_gift, R.string.purpose_example_gift), Savings(R.string.savings, R.string.purpose_example_savings), Business(R.string.business, R.string.purpose_example_business), Other(R.string.something_else, R.string.purpose_example_other),
}

enum class TransferStatus(@StringRes val label: Int, val canCancel: Boolean) {
    Created(R.string.transfer_created, true),
    Paid(R.string.payment_received, true),
    Sending(R.string.on_its_way, false),
    Delivered(R.string.delivered, false),
    Cancelled(R.string.cancelled, false),
    Failed(R.string.couldn_t_complete, false),
}

data class Transfer(val id: String, val recipientName: String, val send: Money, val receive: Money, val status: TransferStatus)

enum class SendError { AmountTooSmall, QuoteExpired, Network, CancelTooLate }

class SendException(val error: SendError) : Exception(error.name)

/** Where Send gets its quotes and transfers. The real implementation is a Connect client over `proto/`. */
interface SendRepository {
    suspend fun quote(send: Money): Quote
    suspend fun recipients(): List<Recipient>
    suspend fun lockRate(quoteId: String): Quote
    suspend fun createTransfer(key: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose): Transfer
    fun track(transfer: Transfer): Flow<Transfer>
    suspend fun cancel(transfer: Transfer): Transfer
}

/**
 * Preview-only stand-in for the server so the flow can be designed and reviewed.
 * The fee and rate arithmetic here is the fixture's; the app never does it.
 */
class PreviewSendRepository(private val saved: com.borderless.android.recipients.RecipientsRepository = com.borderless.android.recipients.PreviewRecipientsRepository()) : SendRepository {
    private val rate = BigDecimal("165.00")
    private val quotes = mutableMapOf<String, Quote>()
    private var seq = 0

    override suspend fun quote(send: Money): Quote {
        delay(280)
        if (send.minorUnits < 100) throw SendException(SendError.AmountTooSmall)
        val fee = BigDecimal(send.minorUnits).multiply(BigDecimal("0.015")).setScale(0, RoundingMode.HALF_UP).toLong()
        val rate = com.borderless.android.wallet.Currency.of(send.currency)?.let { BigDecimal.valueOf(it.etbRate).setScale(2, RoundingMode.HALF_UP) } ?: rate
        val receive = BigDecimal(send.minorUnits - fee).multiply(rate).setScale(0, RoundingMode.HALF_DOWN).toLong()
        return Quote("q${++seq}", send, Money(fee, send.currency), rate, Money(receive, "ETB"), 15 * 60)
            .also { quotes[it.id] = it }
    }

    override suspend fun recipients(): List<Recipient> = saved.list()

    override suspend fun lockRate(quoteId: String): Quote {
        delay(350)
        return quotes[quoteId] ?: throw SendException(SendError.QuoteExpired)
    }

    override suspend fun createTransfer(key: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose): Transfer {
        delay(700)
        return Transfer("tr-$key".take(11), recipient.displayName, quote.send, quote.receive, TransferStatus.Created)
    }

    override fun track(transfer: Transfer): Flow<Transfer> = flow {
        for (status in listOf(TransferStatus.Paid, TransferStatus.Sending, TransferStatus.Delivered)) {
            delay(2600)
            emit(transfer.copy(status = status))
        }
    }

    override suspend fun cancel(transfer: Transfer): Transfer {
        delay(400)
        return transfer.copy(status = TransferStatus.Cancelled)
    }
}
