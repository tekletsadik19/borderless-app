package com.borderless.android.wallet

import com.borderless.android.home.Money
import com.borderless.common.v1.Money as ProtoMoney
import com.borderless.common.v1.money
import com.borderless.wallet.v1.EntryKind
import com.borderless.wallet.v1.MoveStatus
import com.borderless.wallet.v1.WalletServiceClient
import com.borderless.wallet.v1.convertRequest
import com.borderless.wallet.v1.debitRequest
import com.borderless.wallet.v1.getBalancesRequest
import com.borderless.wallet.v1.listEntriesRequest
import com.borderless.wallet.v1.refundRequest
import com.borderless.wallet.v1.topUpRequest
import com.borderless.wallet.v1.TopUpMethod as ProtoMethod
import com.connectrpc.ProtocolClientConfig
import com.connectrpc.ResponseMessage
import com.connectrpc.extensions.GoogleJavaLiteProtobufStrategy
import com.connectrpc.impl.ProtocolClient
import com.connectrpc.okhttp.ConnectOkHttpClient
import com.connectrpc.protocols.NetworkProtocol
import java.time.Instant
import java.time.ZoneId
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.OkHttpClient

/**
 * The real `wallet.v1.WalletService` (iOS `RealWalletClient`): balances and history come from the ledger, and every
 * move is posted under the caller's `reference`, so a retry after a dropped connection never moves money twice.
 * Every call carries the signed-in person's bearer token. The money is simulated until a partner is signed.
 *
 * Savings moves are the Savings service's to post (it writes the same ledger account), so the debit and refund
 * for a `savings-` reference are skipped here once Savings is real. For now Savings is a preview, so they go through.
 */
class ConnectWalletClient(
    host: String,
    private val token: suspend () -> String,
    okHttp: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).writeTimeout(15, TimeUnit.SECONDS).build(),
) : WalletRepository {
    private val service: WalletServiceClient

    init {
        require(host.startsWith("https://")) { "Wallet endpoint must use HTTPS" }
        service = WalletServiceClient(
            ProtocolClient(
                ConnectOkHttpClient(okHttp),
                ProtocolClientConfig(
                    host = host.trimEnd('/'),
                    serializationStrategy = GoogleJavaLiteProtobufStrategy(),
                    networkProtocol = NetworkProtocol.CONNECT,
                    ioCoroutineContext = Dispatchers.IO,
                ),
            ),
        )
    }

    // Everyone has euro and dollar accounts, so a new person sees 0 in both, not a missing one.
    private val held = MutableStateFlow(mapOf(Currency.EUR to 0L, Currency.USD to 0L))
    private val history = MutableStateFlow<List<WalletEntry>>(emptyList())
    override val balances: StateFlow<Map<Currency, Long>> = held.asStateFlow()
    override val entries: StateFlow<List<WalletEntry>> = history.asStateFlow()

    private suspend fun headers(): Map<String, List<String>> =
        try { mapOf("Authorization" to listOf("Bearer ${token()}")) } catch (e: Exception) { throw WalletFailure() }

    /** Reads the ledger again. Called when Home opens and after every move. Failures keep what is on screen. */
    suspend fun refresh() {
        runCatching {
            val b = service.getBalances(getBalancesRequest { }, headers()).unwrap()
            val fromServer = b.balancesList.mapNotNull { m -> Currency.of(m.currencyCode)?.let { it to m.minorUnits } }.toMap()
            held.value = mapOf(Currency.EUR to 0L, Currency.USD to 0L) + fromServer
            history.value = service.listEntries(listEntriesRequest { }, headers()).unwrap().entriesList.mapNotNull(::entry)
        }
    }

    override suspend fun credit(money: Money, method: TopUpMethod, reference: String) {
        val r = service.topUp(topUpRequest {
            idempotencyKey = reference
            this.method = if (method == TopUpMethod.Bank) ProtoMethod.TOP_UP_METHOD_BANK else ProtoMethod.TOP_UP_METHOD_CARD
            amount = proto(money)
        }, headers()).unwrap()
        require(r.status, r.failureReason)
        refresh()
    }

    override suspend fun debit(money: Money, reference: String) {
        val r = service.debit(debitRequest { idempotencyKey = reference; amount = proto(money) }, headers()).unwrap()
        require(r.status, r.failureReason)
        refresh()
    }

    override suspend fun refund(money: Money, reference: String) {
        val r = service.refund(refundRequest { idempotencyKey = reference; amount = proto(money) }, headers()).unwrap()
        require(r.status, r.failureReason)
        refresh()
    }

    override suspend fun convert(from: Money, to: Money, reference: String) {
        val r = service.convert(convertRequest {
            idempotencyKey = reference
            this.from = proto(from)
            this.to = proto(to)
        }, headers()).unwrap()
        require(r.status, r.failureReason)
        refresh()
    }

    internal companion object {
        fun proto(m: Money): ProtoMoney = money { currencyCode = m.currency; minorUnits = m.minorUnits }

        fun entry(e: com.borderless.wallet.v1.WalletEntry): WalletEntry? {
            val amount = Money(e.money.minorUnits, e.money.currencyCode)
            val kind = when (e.kind) {
                EntryKind.ENTRY_KIND_TOP_UP ->
                    WalletEntryKind.TopUp(if (e.method == ProtoMethod.TOP_UP_METHOD_BANK) TopUpMethod.Bank else TopUpMethod.Card)
                EntryKind.ENTRY_KIND_REFUND -> WalletEntryKind.Refund
                EntryKind.ENTRY_KIND_CONVERSION -> WalletEntryKind.Conversion(Money(e.counterMoney.minorUnits, e.counterMoney.currencyCode))
                else -> return null
            }
            val at = java.time.LocalDateTime.ofInstant(Instant.ofEpochSecond(e.createdAtUnix), ZoneId.systemDefault())
            return WalletEntry(e.id, kind, amount, at)
        }

        /** A move that did not settle becomes the one failure the app knows. */
        fun require(status: MoveStatus, reason: String) {
            if (status != MoveStatus.MOVE_STATUS_SETTLED) throw WalletFailure(reason == "INSUFFICIENT_FUNDS")
        }

        fun <T : Any> ResponseMessage<T>.unwrap(): T {
            var message: T? = null
            var failure: Throwable? = null
            success { message = it.message }
            failure { failure = it.cause }
            failure?.let { android.util.Log.w("Wallet", "call failed: ${(it as? com.connectrpc.ConnectException)?.code} ${it.message}"); throw WalletFailure() }
            return message ?: throw WalletFailure()
        }
    }

    private fun <T : Any> ResponseMessage<T>.unwrap(): T = with(Companion) { unwrap() }
    private fun require(status: MoveStatus, reason: String) = Companion.require(status, reason)
    private fun entry(e: com.borderless.wallet.v1.WalletEntry) = Companion.entry(e)
    private fun proto(m: Money) = Companion.proto(m)
}
