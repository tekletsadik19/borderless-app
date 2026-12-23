package com.borderless.android.net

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

/** A Connect call that did not succeed. [code] is the Connect status (null for a dropped connection). */
class ApiException(val code: Code?, message: String? = null) : Exception(message ?: code?.name ?: "network")

/** One Connect client per backend host. HTTPS only: money and identity never travel in the clear. */
fun connectClient(host: String, okHttp: OkHttpClient = defaultOkHttp()): ProtocolClient {
    require(host.startsWith("https://")) { "Backend endpoint must use HTTPS" }
    return ProtocolClient(
        ConnectOkHttpClient(okHttp),
        ProtocolClientConfig(
            host = host.trimEnd('/'),
            serializationStrategy = GoogleJavaLiteProtobufStrategy(),
            networkProtocol = NetworkProtocol.CONNECT,
            ioCoroutineContext = Dispatchers.IO,
        ),
    )
}

fun defaultOkHttp(): OkHttpClient = OkHttpClient.Builder()
    .connectTimeout(15, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).writeTimeout(15, TimeUnit.SECONDS).build()

/** The signed-in person's bearer header; a session that cannot refresh is a failed call, not a crash. */
suspend fun bearer(token: suspend () -> String): Map<String, List<String>> =
    try { mapOf("Authorization" to listOf("Bearer ${token()}")) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (e: Exception) { throw ApiException(Code.UNAUTHENTICATED) }

/** The message, or an [ApiException] carrying the Connect code. */
fun <T : Any> ResponseMessage<T>.orThrow(): T {
    var message: T? = null
    var failure: Throwable? = null
    success { message = it.message }
    failure { failure = it.cause }
    failure?.let { throw ApiException((it as? ConnectException)?.code, it.message) }
    return message ?: throw ApiException(null)
}
