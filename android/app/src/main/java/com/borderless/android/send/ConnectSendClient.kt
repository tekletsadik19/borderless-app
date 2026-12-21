package com.borderless.android.send

import com.borderless.android.R
import com.borderless.android.home.Money
import com.borderless.android.home.TransferItem
import com.borderless.android.home.TransferTone
import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.android.recipients.RecipientsRepository
import com.borderless.common.v1.money
import com.borderless.quotes.v1.QuotesServiceClient
import com.borderless.quotes.v1.getQuoteRequest
import com.borderless.quotes.v1.lockRateRequest
import com.borderless.transfers.v1.Status
import com.borderless.transfers.v1.TransfersServiceClient
import com.borderless.transfers.v1.cancelTransferRequest
import com.borderless.transfers.v1.createTransferRequest
import com.borderless.transfers.v1.getTransferRequest
import com.borderless.transfers.v1.listTransfersRequest
import com.borderless.transfers.v1.requestRefundRequest
import com.connectrpc.Code
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow

/**
 * The real `quotes.v1.QuotesService` and `transfers.v1.TransfersService` (iOS `RealQuotesClient`, `RealTransfersClient`).
 * The rate, fee and payout are computed on the server; this class only carries them. The server pays from the wallet
 * itself, so the app reloads balances after a transfer and never debits on its own. The public front serves unary
 * calls, so [track] polls `GetTransfer`.
 */
class ConnectSendClient(
    host: String,
    private val token: suspend () -> String,
    private val saved: RecipientsRepository,
    private val pollMillis: Long = 1500,
) : SendRepository {
    private val quotesApi = QuotesServiceClient(connectClient(host))
    private val transfersApi = TransfersServiceClient(connectClient(host))
    private val issued = mutableMapOf<String, Quote>()
    private var names = mapOf<String, String>()

    override suspend fun quote(send: Money): Quote {
        val r = call(tooSmall = true) { quotesApi.getQuote(getQuoteRequest { sendAmount = proto(send) }, bearer(token)).orThrow() }
        return Quote(
            r.quoteId, domain(r.sendAmount), domain(r.fee), BigDecimal.valueOf(r.exchangeRate), domain(r.receiveAmount), r.validForSeconds,
        ).also { issued[it.id] = it }
    }

    override suspend fun recipients(): List<Recipient> = saved.list().also { names = it.associate { r -> r.id to r.displayName } }

    override suspend fun lockRate(quoteId: String): Quote {
        val q = issued[quoteId] ?: throw SendException(SendError.QuoteExpired)
        val r = call { quotesApi.lockRate(lockRateRequest { this.quoteId = quoteId }, bearer(token)).orThrow() }
        return q.copy(validForSeconds = r.lockedForSeconds).also { issued[quoteId] = it }
    }

    override suspend fun createTransfer(key: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose): Transfer {
        val r = call {
            transfersApi.createTransfer(createTransferRequest {
                idempotencyKey = key; quoteId = quote.id; recipientId = recipient.id; this.purpose = purpose.name.lowercase()
            }, bearer(token)).orThrow()
        }
        names = names + (recipient.id to recipient.displayName)
        return transfer(r.transfer, recipient.displayName, quote.send, quote.receive)
    }

    override fun track(transfer: Transfer): Flow<Transfer> = flow {
        var last = transfer.status
        var failures = 0
        while (true) {
            try {
                val t = transfersApi.getTransfer(getTransferRequest { transferId = transfer.id }, bearer(token)).orThrow().transfer
                failures = 0
                val next = transfer(t, transfer.recipientName, transfer.send, transfer.receive)
                if (next.status != last) { last = next.status; emit(next) }
                if (t.status in TERMINAL) break
            } catch (e: CancellationException) { throw e } catch (e: Exception) {
                if (++failures >= 5) break
            }
            delay(pollMillis)
        }
    }

    /** Before the money is taken this is a cancel; once it was, a refund request that returns it. Past that, too late. */
    override suspend fun cancel(transfer: Transfer): Transfer {
        if (!transfer.status.canCancel) throw SendException(SendError.CancelTooLate)
        try {
            if (transfer.status == TransferStatus.Paid) {
                val r = transfersApi.requestRefund(requestRefundRequest { transferId = transfer.id; reason = "sender requested cancellation" }, bearer(token)).orThrow()
                return transfer(r.transfer, transfer.recipientName, transfer.send, transfer.receive)
            }
            val c = transfersApi.cancelTransfer(cancelTransferRequest { transferId = transfer.id }, bearer(token)).orThrow()
            if (!c.cancelled) throw SendException(SendError.CancelTooLate)
            val now = transfersApi.getTransfer(getTransferRequest { transferId = transfer.id }, bearer(token)).orThrow().transfer
            return transfer(now, transfer.recipientName, transfer.send, transfer.receive)
        } catch (e: ApiException) {
            throw SendException(if (e.code == Code.FAILED_PRECONDITION || e.code == Code.NOT_FOUND) SendError.CancelTooLate else SendError.Network)
        }
    }

    /** The live euro-to-birr rate, as the quotes service prices one euro. */
    suspend fun rate(): Double =
        call { quotesApi.getQuote(getQuoteRequest { sendAmount = proto(Money(100_00, "EUR")) }, bearer(token)).orThrow() }.exchangeRate

    /** Recent transfers for Home and Activity, newest first. */
    suspend fun history(): List<TransferItem> {
        val list = transfersApi.listTransfers(listTransfersRequest { }, bearer(token)).orThrow().transfersList
        if (list.any { it.recipientId !in names }) runCatching { recipients() }
        return list.map { t ->
            val status = status(t.status)
            TransferItem(
                id = t.transferId, recipientName = names[t.recipientId] ?: t.recipientId,
                send = domain(t.sendAmount), receive = domain(t.receiveAmount),
                statusRes = when (t.status) {
                    Status.STATUS_REFUNDED -> R.string.cancelled
                    else -> status.label
                },
                tone = when (status) { TransferStatus.Delivered -> TransferTone.Done; TransferStatus.Failed, TransferStatus.Cancelled -> TransferTone.Failed; else -> TransferTone.Progress },
                createdAt = created(t.createdAt), refunded = t.status == Status.STATUS_REFUNDED,
            )
        }.sortedByDescending { it.createdAt }
    }

    private fun transfer(t: com.borderless.transfers.v1.Transfer, name: String, fallbackSend: Money, fallbackReceive: Money) = Transfer(
        t.transferId, name,
        if (t.sendAmount.currencyCode.isEmpty()) fallbackSend else domain(t.sendAmount),
        if (t.receiveAmount.currencyCode.isEmpty()) fallbackReceive else domain(t.receiveAmount),
        status(t.status),
    )

    /** A failed call is the network, except an amount the server refuses (too small) and a quote that is gone. */
    private suspend fun <T> call(tooSmall: Boolean = false, block: suspend () -> T): T = try { block() } catch (e: ApiException) {
        throw SendException(when (e.code) {
            Code.INVALID_ARGUMENT -> if (tooSmall) SendError.AmountTooSmall else SendError.Network
            Code.NOT_FOUND, Code.FAILED_PRECONDITION -> SendError.QuoteExpired
            else -> SendError.Network
        })
    }

    internal companion object {
        val TERMINAL = setOf(Status.STATUS_COMPLETED, Status.STATUS_FAILED, Status.STATUS_CANCELLED, Status.STATUS_REFUNDED)
        fun proto(m: Money) = money { currencyCode = m.currency; minorUnits = m.minorUnits }
        fun domain(m: com.borderless.common.v1.Money) = Money(m.minorUnits, m.currencyCode)
        fun status(s: Status) = when (s) {
            Status.STATUS_PAY_IN_SETTLED -> TransferStatus.Paid
            Status.STATUS_PAYOUT_PENDING -> TransferStatus.Sending
            Status.STATUS_COMPLETED -> TransferStatus.Delivered
            Status.STATUS_CANCELLED, Status.STATUS_REFUNDED -> TransferStatus.Cancelled
            Status.STATUS_FAILED -> TransferStatus.Failed
            else -> TransferStatus.Created
        }
        fun created(rfc3339: String): LocalDateTime =
            runCatching { LocalDateTime.ofInstant(Instant.parse(rfc3339), ZoneId.systemDefault()) }.getOrDefault(LocalDateTime.now())
    }
}
