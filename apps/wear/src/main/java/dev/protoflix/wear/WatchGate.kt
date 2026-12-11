package dev.protoflix.wear

import android.content.Context
import android.net.ConnectivityManager
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.originOf
import dev.protoflix.core.discovery.ProofWindow
import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.discovery.ServerIdentity.Check
import kotlinx.coroutines.runBlocking
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import java.io.IOException

/**
 * What the watch does with a check of its server's identity (audit V1, 6.6), the same rules as the phone's ServerGate.
 * [announced] is the fingerprint mDNS gave for the server picked from the list, null for a typed address.
 */
sealed interface Verdict {
    /** Send the requests; [pin] is the key to keep from now on, null to keep what is kept. */
    data class Go(val pin: String? = null) : Verdict

    /** Another server than the one pinned, or than the one announced: send it nothing. */
    data object Refuse : Verdict

    /** Nobody answered: nothing sent, asked again at the next request. */
    data object Retry : Verdict
}

fun verdict(check: Check, announced: String?): Verdict = when (check) {
    is Check.Same -> Verdict.Go()
    is Check.Succeeded -> Verdict.Go(check.key)
    is Check.NotPinned -> {
        val key = check.key
        when {
            key == null -> if (announced == null) Verdict.Go() else Verdict.Refuse
            // Picked from the list: the key that proves itself must be the one the network announced.
            announced != null && ServerIdentity.fingerprint(key) != announced.lowercase() -> Verdict.Refuse
            else -> Verdict.Go(key)
        }
    }
    is Check.Changed, Check.BadProof -> Verdict.Refuse
    is Check.Unreachable -> Verdict.Retry
}

/**
 * Nothing leaves for the watch's server before it proves who it is: its key is pinned at the first contact (before
 * the pairing code is even asked for), then a fresh signed nonce is asked before any request, for as long as core's
 * [ProofWindow] lets a proof count: one network, no broken connection, five minutes at most. Another
 * key, a bad proof, or no key where one was pinned: the request fails unsent and [changed] says it on screen. A key the
 * server rotated on purpose (ADR 0066, signed by the pinned one) is pinned in its place.
 *
 * Unlike the phone, the watch does not look for its server at another address: it offers to pick a server again.
 * Over plain HTTP a man in the middle relaying to the real server still passes; HTTPS remains the fix.
 */
class WatchGate(private val context: Context, private val store: WatchStore, private val bare: OkHttpClient) : Interceptor {
    private val lock = Any()

    /** How long a proof counts, shared with the phone and the TV; [install] puts it on the client. */
    val window = ProofWindow()

    /** The saved server failed its check: the screen offers to choose a server again. */
    var changed by mutableStateOf(false)

    private fun here(origin: String) =
        "$origin|${runCatching { context.getSystemService(ConnectivityManager::class.java)?.activeNetwork }.getOrNull()}"

    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val server = store.server ?: return chain.proceed(request)
        val origin = originOf(server) ?: return chain.proceed(request)
        if (originOf(request.url.toString()) != origin || request.url.encodedPath == INFO) {
            // A credential never leaves for an address that is not the proven server's.
            if (request.header("Authorization") != null || request.header("X-Device-Secret") != null) throw NotTheSameServer()
            return chain.proceed(request)
        }
        if (!window.holds(here(origin))) synchronized(lock) { if (!window.holds(here(origin))) prove(server, origin) }
        return chain.proceed(request)
    }

    /** The client the app speaks through: this gate, then core's window over every connection to the server. */
    fun install(builder: OkHttpClient.Builder): OkHttpClient =
        window.install(builder.addInterceptor(this), { store.server }, ::proveNow).build()

    /** For the window, just before a request goes out: proven again, or not. */
    private fun proveNow(): Boolean {
        val server = store.server ?: return false
        val origin = originOf(server) ?: return false
        return runCatching { synchronized(lock) { prove(server, origin) } }.isSuccess
    }

    private fun prove(server: String, origin: String) {
        if (changed) throw NotTheSameServer()
        val check = runBlocking { ServerIdentity.check(Api(server, { null }, { null }, OkHttpTransport(bare), "wearos"), store.serverKey) }
        when (val v = verdict(check, store.announced)) {
            is Verdict.Go -> {
                v.pin?.let { store.serverKey = it }
                window.proven(here(origin))
            }
            Verdict.Refuse -> {
                Log.w("ProtoFlix", "the server at the saved address is not the pinned one: $check")
                changed = true
                throw NotTheSameServer()
            }
            Verdict.Retry -> throw IOException("server not proven", (check as? Check.Unreachable)?.cause)
        }
    }

    /** Another server was chosen: what was proven of the last one no longer counts. */
    fun reset() {
        window.lose()
        changed = false
    }

    class NotTheSameServer : IOException("not the pinned server")

    private companion object {
        const val INFO = "/api/v1/server/info"
    }
}
