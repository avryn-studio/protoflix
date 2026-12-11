package dev.protoflix.core.discovery

import okhttp3.Call
import okhttp3.Connection
import okhttp3.EventListener
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import java.io.IOException
import java.util.Collections
import java.util.WeakHashMap

/**
 * How long a proof of the server's identity counts (audit V1, 6.6), the same for the phone, the TV and the watch.
 *
 * A proof holds for one place (the server's origin on one network) and for [lastsMs] at most. It is lost as soon as a
 * call to the server fails in any way: a refused connection, a reset, a stream cut while it was read. A device that takes
 * the server's address over has to break the connections the apps had, so whoever answers next proves itself first.
 *
 * [install] puts that on an OkHttp client: a listener that loses the proof on any failure towards the server, and a
 * last check just before a request goes on the wire. A request to the server (other than `/server/info`) leaves only
 * on a connection this client knew before the last proof that counts: a new connection, one taken from the pool for
 * the first time, a retry after a failure (OkHttp silently retries a stale connection, possibly on a new one to
 * someone else) or a proof run out make it prove the server again first, with `prove`, which asks `/server/info`
 * through a client without this window. A request that cannot be proven fails unsent.
 *
 * Seen on the emulator (2026-12-11): with a proof kept for the network alone, a server put at the old one's address
 * received a request with the session's token.
 *
 * What remains: the proof is asked over a connection of its own, made in the same instant as the request's; a device
 * that took the address in between would have to answer one and not the other. Over plain HTTP, a man in the middle
 * relaying to the real server passes; HTTPS is the fix.
 */
class ProofWindow(
    private val lastsMs: Long = LASTS_MS,
    private val now: () -> Long = System::currentTimeMillis,
) {
    @Volatile private var place: Any? = null
    @Volatile private var at = 0L
    private val proving = Any()

    /** Called when a proof is lost: the app asks again (the TV's guard, for one). */
    @Volatile var onLost: (() -> Unit)? = null

    /** The server proved itself at [place] (its origin on this network, say). */
    fun proven(place: Any) {
        this.place = place
        at = now()
    }

    /** Whether a proof made at [place] still counts. */
    fun holds(place: Any): Boolean = this.place == place && fresh()

    /** Whether some proof still counts, wherever it was made. */
    val valid: Boolean get() = place != null && fresh()

    private fun fresh() = now() - at < lastsMs

    /** Whether a proof counts that was made at [since] or after. */
    fun provenSince(since: Long): Boolean = valid && at >= since

    /** Nothing counts until the server proves itself again. */
    fun lose() {
        if (place == null) return
        place = null
        onLost?.invoke()
    }

    /**
     * Guards [builder]'s requests to [origin] (null: no server, nothing guarded). [prove] proves the server now,
     * blocking, through a client without this window; true when it did (and called [proven]).
     */
    fun install(builder: OkHttpClient.Builder, origin: () -> String?, prove: () -> Boolean): OkHttpClient.Builder {
        // When this client first saw each connection: a proof must come after it.
        val seen = Collections.synchronizedMap(WeakHashMap<Connection, Long>())
        fun ours(url: HttpUrl) = origin()?.let { sameOrigin(it, url) } == true
        return builder
            .eventListenerFactory {
                object : EventListener() {
                    private fun broke(call: Call) {
                        // The app cancelling its own call (a screen left, a stream closed) breaks nothing.
                        if (call.isCanceled() || !ours(call.request().url)) return
                        lose()
                    }
                    override fun connectFailed(call: Call, inetSocketAddress: java.net.InetSocketAddress, proxy: java.net.Proxy, protocol: okhttp3.Protocol?, ioe: IOException) = broke(call)
                    override fun requestFailed(call: Call, ioe: IOException) = broke(call)
                    override fun responseFailed(call: Call, ioe: IOException) = broke(call)
                    override fun callFailed(call: Call, ioe: IOException) = broke(call)
                }
            }
            .addNetworkInterceptor(Interceptor { chain ->
                val request = chain.request()
                if (ours(request.url) && request.url.encodedPath != INFO) {
                    val since = chain.connection()?.let { c -> synchronized(seen) { seen.getOrPut(c) { now() } } } ?: now()
                    if (!provenSince(since)) synchronized(proving) {
                        // Another request may have proven the server meanwhile.
                        if (!provenSince(since) && !prove()) throw NotProven()
                    }
                }
                chain.proceed(request)
            })
    }

    /** The request would not be sent: the server did not prove itself again. */
    class NotProven : IOException("server identity not proven again")

    companion object {
        const val LASTS_MS = 5 * 60_000L
        const val INFO = "/api/v1/server/info"

        /** [server] (an address as saved) and [url] share scheme, host and port. */
        fun sameOrigin(server: String, url: HttpUrl): Boolean {
            val s = server.toHttpUrlOrNull() ?: return false
            return s.scheme == url.scheme && s.host == url.host && s.port == url.port
        }
    }
}
