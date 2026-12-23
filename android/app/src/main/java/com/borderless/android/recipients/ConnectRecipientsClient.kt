package com.borderless.android.recipients

import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import com.borderless.recipients.v1.PayoutRail as ProtoRail
import com.borderless.recipients.v1.Recipient as ProtoRecipient
import com.borderless.recipients.v1.RecipientsServiceClient
import com.borderless.recipients.v1.addRecipientRequest
import com.borderless.recipients.v1.checkRecipientNameRequest
import com.borderless.recipients.v1.listRecipientsRequest
import com.borderless.recipients.v1.removeRecipientRequest
import com.borderless.recipients.v1.renameRecipientRequest
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.ProtocolClientConfig
import com.connectrpc.ResponseMessage
import com.connectrpc.extensions.GoogleJavaLiteProtobufStrategy
import com.connectrpc.impl.ProtocolClient
import com.connectrpc.okhttp.ConnectOkHttpClient
import com.connectrpc.protocols.NetworkProtocol
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import okhttp3.OkHttpClient

/**
 * The real `recipients.v1.RecipientsService` (iOS `RealRecipientsClient`). Every call carries the signed-in
 * person's bearer token, and the server only ever shows that person's recipients.
 */
class ConnectRecipientsClient(
    host: String,
    private val token: suspend () -> String,
    okHttp: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).writeTimeout(15, TimeUnit.SECONDS).build(),
) : RecipientsRepository {
    private val service: RecipientsServiceClient

    init {
        require(host.startsWith("https://")) { "Recipients endpoint must use HTTPS" }
        service = RecipientsServiceClient(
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

    private suspend fun headers(): Map<String, List<String>> =
        try { mapOf("Authorization" to listOf("Bearer ${token()}")) } catch (e: Exception) { throw RecipientException(RecipientError.Network) }

    override suspend fun list(): List<Recipient> =
        service.listRecipients(listRecipientsRequest { }, headers()).unwrap().recipientsList.mapNotNull(::recipient)

    override suspend fun checkName(rail: PayoutRail, accountReference: String): String? {
        val response = service.checkRecipientName(checkRecipientNameRequest {
            this.rail = proto(rail)
            this.accountReference = accountReference
        }, headers()).unwrap()
        return if (response.found) response.resolvedName else null
    }

    override suspend fun add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String): Recipient {
        val response = service.addRecipient(addRecipientRequest {
            this.rail = proto(rail)
            this.accountReference = accountReference
            this.displayName = displayName
            this.confirmedResolvedName = confirmedResolvedName
        }, headers()).unwrap()
        // The server stores its own normalized account and the partner's spelling of the name: read the saved one back.
        return list().firstOrNull { it.id == response.recipientId }
            ?: Recipient(response.recipientId, displayName, confirmedResolvedName, rail, accountReference)
    }

    override suspend fun rename(id: String, displayName: String): Recipient {
        val response = service.renameRecipient(renameRecipientRequest {
            recipientId = id
            this.displayName = displayName
        }, headers()).unwrap()
        return recipient(response.recipient) ?: throw RecipientException(RecipientError.Network)
    }

    override suspend fun remove(id: String) {
        service.removeRecipient(removeRecipientRequest { recipientId = id }, headers()).unwrap()
    }

    private fun recipient(value: ProtoRecipient): Recipient? =
        rail(value.rail)?.let { Recipient(value.recipientId, value.displayName, value.resolvedName, it, value.accountReference) }

    internal companion object {
        fun proto(rail: PayoutRail): ProtoRail = when (rail) {
            PayoutRail.Telebirr -> ProtoRail.PAYOUT_RAIL_TELEBIRR
            PayoutRail.Mpesa -> ProtoRail.PAYOUT_RAIL_MPESA
            PayoutRail.Kacha -> ProtoRail.PAYOUT_RAIL_KACHA
            PayoutRail.Yaya -> ProtoRail.PAYOUT_RAIL_YAYA
            PayoutRail.Bank -> ProtoRail.PAYOUT_RAIL_BANK
            PayoutRail.CbeBirr -> ProtoRail.PAYOUT_RAIL_CBE_BIRR
            PayoutRail.CashPickup -> ProtoRail.PAYOUT_RAIL_CASH_PICKUP
        }

        fun rail(proto: ProtoRail): PayoutRail? = when (proto) {
            ProtoRail.PAYOUT_RAIL_TELEBIRR -> PayoutRail.Telebirr
            ProtoRail.PAYOUT_RAIL_MPESA -> PayoutRail.Mpesa
            ProtoRail.PAYOUT_RAIL_KACHA -> PayoutRail.Kacha
            ProtoRail.PAYOUT_RAIL_YAYA -> PayoutRail.Yaya
            ProtoRail.PAYOUT_RAIL_BANK -> PayoutRail.Bank
            ProtoRail.PAYOUT_RAIL_CBE_BIRR -> PayoutRail.CbeBirr
            ProtoRail.PAYOUT_RAIL_CASH_PICKUP -> PayoutRail.CashPickup
            else -> null
        }

        /** The server's status codes, as the add and edit screens show them. */
        fun errorFor(code: Code?): RecipientError = when (code) {
            Code.FAILED_PRECONDITION -> RecipientError.NameMismatch
            Code.ALREADY_EXISTS -> RecipientError.Duplicate
            else -> RecipientError.Network
        }
    }
}

private fun <T : Any> ResponseMessage<T>.unwrap(): T {
    var message: T? = null
    var failure: Throwable? = null
    success { message = it.message }
    failure { failure = it.cause }
    failure?.let { android.util.Log.w("Recipients", "call failed: ${(it as? ConnectException)?.code} ${it.message}"); throw RecipientException(ConnectRecipientsClient.errorFor((it as? ConnectException)?.code)) }
    return message ?: throw RecipientException(RecipientError.Network)
}
