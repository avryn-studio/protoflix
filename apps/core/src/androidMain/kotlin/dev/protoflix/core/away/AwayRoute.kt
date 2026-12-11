package dev.protoflix.core.away

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.util.Log
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.away.ConnectionPath.Why
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.Dns
import java.net.ConnectException
import java.net.Inet6Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.net.SocketAddress
import java.net.URI
import java.net.UnknownHostException
import java.security.MessageDigest
import java.util.Base64
import javax.net.SocketFactory

/**
 * The app's way to its server, at home or away (ADR 0067). The app's one OkHttp client takes [socketFactory] and [dns]:
 * a connection to the saved server's address goes there directly when it can, and otherwise through the boxes, by the
 * meeting point: the Go library (libpfaway) opens QUIC to the server's pinned key and listens on 127.0.0.1, where
 * each connection, once it gave the secret of the launch, is carried in a QUIC stream to the server's API. Addresses,
 * tokens, players and images see nothing of it: ExoPlayer reads its HLS through the same client.
 *
 * Chosen once per network: a direct TCP connection first (1.5 s at most), then the way through the boxes, when the
 * server has its meeting point on ([refresh] learns it at home). Another network forgets the choice and closes the way.
 *
 * [server] is the saved server's address, [pinnedKey] its `ed25519:` key, [deviceSecret] this device's secret;
 * [loadMeet] and [saveMeet] keep what [refresh] learnt: the meeting point's `host:port`, [OFF], or [OUTDATED].
 */
class AwayRoute(
    context: Context,
    private val server: () -> String?,
    private val pinnedKey: () -> String?,
    private val deviceSecret: () -> String?,
    private val loadMeet: () -> String?,
    private val saveMeet: (String?) -> Unit,
) {
    private val lock = Any()
    private val state = MutableStateFlow<ConnectionPath>(ConnectionPath.Unknown)

    /** Where the connection goes now, for the line on screen. */
    val path: StateFlow<ConnectionPath> get() = state

    /** Called when the choice is forgotten (another network): the client's pooled connections lead nowhere now. */
    @Volatile var onReset: (() -> Unit)? = null

    @Volatile private var port = 0
    @Volatile private var preface: ByteArray? = null
    @Volatile private var failedAt = 0L
    @Volatile private var network: Network? = null

    /** The server address the choice was made for: another one (the server followed to a new address) chooses again. */
    private var chosenFor: String? = null

    init {
        val cm = context.getSystemService(ConnectivityManager::class.java)
        runCatching {
            cm?.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(n: Network) {
                    if (n != network) {
                        network = n
                        reset()
                    }
                }

                override fun onLost(n: Network) {
                    if (n == network) {
                        network = null
                        reset()
                    }
                }
            })
        }.onFailure { Log.w(TAG, "network changes not watched", it) }
    }

    /** Forgets the choice and closes the way: the next connection chooses again, on the network of the moment. */
    fun reset() {
        synchronized(lock) {
            if (port > 0) runCatching { AwayNative.stop() }
            port = 0
            preface = null
            failedAt = 0
            state.value = ConnectionPath.Unknown
        }
        onReset?.invoke()
    }

    /**
     * Learns from the server whether it can be reached through the boxes, and where its meeting point is. Called once
     * the server proved itself, at home or away: a server turned on later is known at the next contact.
     */
    suspend fun refresh(api: Api) {
        try {
            val info = api.away()
            saveMeet(if (info.on && !info.meet.isNullOrBlank()) info.meet else OFF)
        } catch (e: ApiError) {
            if (e.status == 404) saveMeet(OUTDATED)
        } catch (_: Exception) {
            // Unreachable now: what was learnt before stays.
        }
    }

    /** The client's sockets: those for the saved server's address go where [choose] says. */
    val socketFactory: SocketFactory = object : SocketFactory() {
        override fun createSocket(): Socket = RoutedSocket()
        override fun createSocket(host: String?, port: Int): Socket = RoutedSocket().apply { connect(InetSocketAddress(host, port)) }
        override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket = createSocket(host, port)
        override fun createSocket(host: InetAddress?, port: Int): Socket = RoutedSocket().apply { connect(InetSocketAddress(host, port)) }
        override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket = createSocket(address, port)
    }

    /**
     * The client's names: the saved server's name, when it means nothing away from home (a name of the local network),
     * resolves to an address that stands for it, which [RoutedSocket] sends through the boxes and never connects to.
     */
    val dns: Dns = Dns { host ->
        try {
            Dns.SYSTEM.lookup(host)
        } catch (e: UnknownHostException) {
            if (host.equals(serverHost(), ignoreCase = true) && possible() == null) {
                listOf(InetAddress.getByAddress(host, byteArrayOf(0, 0, 0, 0)))
            } else {
                throw e
            }
        }
    }

    private fun serverUri(): URI? = server()?.let { runCatching { URI(it) }.getOrNull() }
    private fun serverHost(): String? = serverUri()?.host?.removePrefix("[")?.removeSuffix("]")

    /** Whether [ep] is the saved server's address. */
    private fun isServer(ep: InetSocketAddress): Boolean {
        val uri = serverUri() ?: return false
        val host = uri.host?.removePrefix("[")?.removeSuffix("]") ?: return false
        val port = if (uri.port > 0) uri.port else if (uri.scheme == "https") 443 else 80
        if (ep.port != port) return false
        if (ep.hostString.equals(host, ignoreCase = true)) return true
        // An address written as the URL writes it, or otherwise: compared as addresses, never resolved.
        val addr = ep.address ?: return false
        return isLiteral(host) && runCatching { InetAddress.getByName(host).hostAddress == addr.hostAddress }.getOrDefault(false)
    }

    /** Null when the way through the boxes can be tried, or why not. */
    private fun possible(): Why? {
        val uri = serverUri() ?: return Why.NotPossible
        if (uri.scheme != "http") return Why.NotPossible // the server's API is served in clear inside QUIC
        if (pinnedKey() == null || deviceSecret() == null || !AwayNative.loaded) return Why.NotPossible
        return when (loadMeet()) {
            null, OFF -> Why.MeetOff
            OUTDATED -> Why.Outdated
            else -> null
        }
    }

    /** The local port to connect to instead of [ep], or 0 to connect to it directly. Throws when neither works. */
    private fun choose(ep: InetSocketAddress, timeout: Int): Int = synchronized(lock) {
        val saved = server()
        if (saved != chosenFor) {
            // What was chosen for the old address says nothing of the new one: neither its way nor its failure.
            if (port > 0) runCatching { AwayNative.stop() }
            port = 0
            preface = null
            failedAt = 0
            state.value = ConnectionPath.Unknown
            chosenFor = saved
        }
        when (val p = state.value) {
            ConnectionPath.Local, ConnectionPath.Public -> return 0
            is ConnectionPath.Away -> if (port > 0) return port
            is ConnectionPath.Unreachable ->
                if (System.currentTimeMillis() - failedAt < RETRY_MS) throw ConnectException("server unreachable: ${p.why}")
            ConnectionPath.Unknown -> Unit
        }
        val addr = ep.address
        if (addr != null && !addr.isAnyLocalAddress) {
            val direct = Socket()
            try {
                direct.connect(ep, minOf(if (timeout > 0) timeout else DIRECT_MS, DIRECT_MS))
                state.value = if (local(addr)) ConnectionPath.Local else ConnectionPath.Public
                return 0
            } catch (_: Exception) {
                // Not from here: through the boxes, if the server allows it.
            } finally {
                runCatching { direct.close() }
            }
        }
        val why = possible()
        if (why != null) return fail(why)
        val started = start() ?: return fail(Why.NotPossible)
        val st = parse(runCatching { AwayNative.connect(OPEN_MS) }.getOrDefault("{}"))
        if (!st.open) {
            runCatching { AwayNative.stop() }
            port = 0
            return fail(
                when (st.error) {
                    "bad_key" -> Why.KeyChanged
                    "punch_failed" -> Why.NoWay
                    else -> Why.NotThere
                },
            )
        }
        port = started
        state.value = ConnectionPath.Away(st.via == "ipv6", st.connect_ms)
        Log.i(TAG, "server reached through the boxes over ${st.via} in ${st.connect_ms} ms")
        return port
    }

    private fun fail(why: Why): Nothing {
        Log.w(TAG, "server not reached, directly nor through the boxes: $why")
        failedAt = System.currentTimeMillis()
        state.value = ConnectionPath.Unreachable(why)
        throw ConnectException("server unreachable: $why")
    }

    /** Starts the library for the saved server: the local port, or null. */
    private fun start(): Int? {
        val meet = loadMeet() ?: return null
        val key = pinnedKey()?.removePrefix("ed25519:")?.let { runCatching { Base64.getDecoder().decode(it) }.getOrNull() } ?: return null
        val secret = deviceSecret() ?: return null
        val hash = MessageDigest.getInstance("SHA-256").digest(secret.encodeToByteArray())
        val host = meet.substringBeforeLast(':').removePrefix("[").removeSuffix("]")
        val mport = meet.substringAfterLast(':').toIntOrNull() ?: return null
        // Resolved here: Go's own resolver has no resolv.conf to read on Android.
        val addrs = runCatching { InetAddress.getAllByName(host).toList() }.getOrDefault(emptyList())
            .joinToString(",") { if (it is Inet6Address) "[${it.hostAddress?.substringBefore('%')}]:$mport" else "${it.hostAddress}:$mport" }
        if (addrs.isEmpty()) return null
        val p = runCatching { AwayNative.start(addrs, hash, key) }.getOrDefault(-1)
        if (p <= 0) return null
        preface = runCatching { AwayNative.preface() }.getOrNull() ?: return null
        return p
    }

    /** A socket that goes where [choose] says when it connects to the saved server. */
    private inner class RoutedSocket : Socket() {
        override fun connect(endpoint: SocketAddress?, timeout: Int) {
            val ep = endpoint as? InetSocketAddress
            if (ep == null || !isServer(ep)) return super.connect(endpoint, timeout)
            val local = choose(ep, timeout)
            if (local <= 0) return super.connect(endpoint, timeout)
            // 127.0.0.1, where the library listens: the loopback address Java gives may be ::1.
            super.connect(InetSocketAddress(LOOPBACK, local), timeout)
            val secret = preface ?: throw ConnectException("way through the boxes closed")
            getOutputStream().apply { write(secret); flush() }
        }
    }

    @Serializable
    private data class NativeState(
        val open: Boolean = false,
        val via: String? = null,
        val remote: String? = null,
        val connect_ms: Long = 0,
        val error: String? = null,
    )

    private fun parse(s: String) = runCatching { json.decodeFromString(NativeState.serializer(), s) }.getOrDefault(NativeState())

    companion object {
        /** What [refresh] keeps when the server's meeting point is off, or when the server is older than it. */
        const val OFF = "off"
        const val OUTDATED = "outdated"

        private const val TAG = "ProtoFlix"
        private val LOOPBACK: InetAddress = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))
        private const val DIRECT_MS = 1_500
        private const val OPEN_MS = 15_000
        private const val RETRY_MS = 10_000L
        private val json = Json { ignoreUnknownKeys = true }

        private fun isLiteral(host: String) = host.all { it.isDigit() || it == '.' } || ':' in host

        /** An address of the home network: private, loopback, link-local, or IPv6's unique local. */
        private fun local(a: InetAddress) =
            a.isSiteLocalAddress || a.isLoopbackAddress || a.isLinkLocalAddress ||
                (a is Inet6Address && (a.address[0].toInt() and 0xfe) == 0xfc)
    }
}

/** The Go library, loaded once; [loaded] false when the app was built without it. */
object AwayNative {
    val loaded: Boolean by lazy { runCatching { System.loadLibrary("pfaway") }.isSuccess }

    @JvmStatic external fun start(meet: String, secretHash: ByteArray, serverKey: ByteArray): Int
    @JvmStatic external fun preface(): ByteArray?
    @JvmStatic external fun connect(timeoutMillis: Int): String
    @JvmStatic external fun state(): String
    @JvmStatic external fun stop()
}
