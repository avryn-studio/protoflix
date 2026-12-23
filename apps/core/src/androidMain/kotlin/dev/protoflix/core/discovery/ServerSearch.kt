package dev.protoflix.core.discovery

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper
import android.util.Log
import java.net.Inet6Address
import java.net.InetAddress

/** Looks for servers until the function it returns is called. The apps' own is [lookForServers]; a test gives another. */
typealias ServerFinder = (onFound: (FoundServer) -> Unit) -> () -> Unit

/** A [ServerSearch] started and stopped from any thread. */
fun lookForServers(context: Context, onFound: (FoundServer) -> Unit): () -> Unit {
    val main = Handler(Looper.getMainLooper())
    lateinit var search: ServerSearch
    main.post { search = ServerSearch(context, onFound).also { it.start() } }
    return { main.post { search.stop() } }
}

/**
 * Servers announcing themselves on the local network, through Android's NSD, until [stop]. Nothing found is no error:
 * the address can still be typed, which remote servers always need anyway. [onFound] runs on the main thread.
 *
 * Both lists have a ceiling (audit V1, zone 6): a device of the network announcing thousands of services cannot make
 * them grow without end. At most [MAX_WAITING] wait to be resolved, the others are let go; at most [MAX_FOUND]
 * distinct servers are given, once each.
 */
class ServerSearch(context: Context, private val onFound: (FoundServer) -> Unit) {
    private val nsd = context.getSystemService(Context.NSD_SERVICE) as NsdManager
    private val main = Handler(Looper.getMainLooper())
    private val waiting = ArrayDeque<NsdServiceInfo>()
    private val given = HashSet<String>()
    private var resolving = false
    private var running = false

    private val listener = object : NsdManager.DiscoveryListener {
        override fun onServiceFound(info: NsdServiceInfo) = main.post { if (waiting.size < MAX_WAITING && given.size < MAX_FOUND) waiting.addLast(info); next() }.let { }
        override fun onServiceLost(info: NsdServiceInfo) = Unit
        override fun onDiscoveryStarted(type: String) = Unit
        override fun onDiscoveryStopped(type: String) = Unit
        override fun onStartDiscoveryFailed(type: String, code: Int) {
            running = false
            Log.w("ProtoFlix", "server search not started: $code")
        }
        override fun onStopDiscoveryFailed(type: String, code: Int) = Unit
    }

    /** One at a time: the system refuses a second resolution while one runs. */
    @Suppress("DEPRECATION")
    private fun next() {
        if (resolving) return
        val info = waiting.removeFirstOrNull() ?: return
        resolving = true
        nsd.resolveService(info, object : NsdManager.ResolveListener {
            override fun onResolveFailed(info: NsdServiceInfo, code: Int) = main.post { resolving = false; next() }.let { }
            override fun onServiceResolved(resolved: NsdServiceInfo) = main.post {
                resolving = false
                val host: InetAddress? = resolved.host
                if (host != null && running && given.size < MAX_FOUND) {
                    val fp = runCatching { resolved.attributes["fp"]?.decodeToString() }.getOrNull()?.takeIf { FINGERPRINT.matches(it) }
                    val server = FoundServer(resolved.serviceName, serverUrl(host.hostAddress.orEmpty(), host is Inet6Address, resolved.port), fp)
                    if (given.add(server.url)) onFound(server)
                }
                next()
            }.let { }
        })
    }

    fun start() {
        running = true
        runCatching { nsd.discoverServices("_protoflix._tcp.", NsdManager.PROTOCOL_DNS_SD, listener) }
            .onFailure { running = false; Log.w("ProtoFlix", "server search not started", it) }
    }

    fun stop() {
        if (running) runCatching { nsd.stopServiceDiscovery(listener) }
        running = false
        main.removeCallbacksAndMessages(null)
        waiting.clear()
    }

    private companion object {
        const val MAX_WAITING = 32
        const val MAX_FOUND = 16
        val FINGERPRINT = Regex("[0-9a-f]{32}")
    }
}
