package dev.protoflix.tv.data

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.discovery.ServerIdentity.Check
import dev.protoflix.core.discovery.ServerSearch
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** Where the check of the remembered server stands. */
enum class Trust {
    /** Asked, no answer yet. */
    Checking,

    /** The pinned key proved itself (or nothing is pinned yet, and nothing contradicts the server). */
    Trusted,

    /** Nobody answers at the address, and the server was not found elsewhere on the network: tried again. */
    Away,

    /** Another key answers at the address, or a proof failed: nothing is sent there. */
    Changed,
}

/**
 * The server's identity, pinned (audit V1, 6.6). The TV keeps the server's key from the first sign-in, and asks for a
 * fresh proof of it before its session token, its device secret or a password go to that address again: at start, on
 * each return to the front, at each change of network. Until the proof holds, [Session] sends none of them.
 *
 * When the address stops answering or holds another key, the TV looks on the local network for the announcement with
 * the pinned fingerprint and follows the server to its new address. A server older than the key is not pinned: it is
 * as soon as a key appears.
 *
 * Limit: this stops a device that took the address. It does not stop a man in the middle relaying to the real server
 * over plain HTTP: HTTPS does.
 */
class ServerGuard(private val context: Context, private val session: Session, private val store: Store, private val scope: CoroutineScope) {
    var trust by mutableStateOf(Trust.Checking)
        private set

    /** Whether some check of this run has ended, whatever it found: the first screen waits for it, never the next ones. */
    var settled by mutableStateOf(false)
        private set

    /** The key the current server proved in the last check, for the pin at sign-in. */
    @Volatile private var proven: Pair<String, String>? = null
    private var job: Job? = null
    private var lastNetwork: Network? = null
    private var checking: String? = null

    /**
     * Checks the remembered server again; whatever was sent before waits until it answers. A check already under way
     * for the same server is kept, unless [force].
     */
    fun recheck(force: Boolean = false) {
        val server = session.server
        if (!force && server != null && server == checking && job?.isActive == true && trust == Trust.Checking) return
        checking = server
        session.verified = null
        job?.cancel()
        if (server == null) {
            trust = Trust.Checking
            return
        }
        trust = Trust.Checking
        job = scope.launch { run() }
    }

    /** At sign-in: the key the server just proved is the one remembered from now on. */
    fun signedIn() {
        val server = session.server ?: return
        val (at, key) = proven ?: return
        if (at == server && store.pinnedKey(server) == null) store.pin(server, key)
    }

    /** The user chose to sign in again at this address: the old pin goes, the next sign-in pins what answers. */
    fun acceptNewServer() {
        session.server?.let { store.pin(it, null) }
        // The secret this TV held for the old server is not handed to the new one.
        store.deviceSecret = null
        session.signedOut()
        recheck()
    }

    /** Checks again whenever the TV joins another network (Wi-Fi to Ethernet, another access point). */
    fun watchNetwork() {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return
        session.network = { runCatching { cm.activeNetwork }.getOrNull() }
        session.onNetworkMoved = { main.post { recheck() } }
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    main.post {
                        val before = lastNetwork
                        lastNetwork = network
                        if (before != null && before != network) recheck(force = true)
                    }
                }
            })
        }.onFailure { Log.w("ProtoFlix", "network changes not watched", it) }
    }

    private suspend fun run() {
        while (true) {
            val server = session.server ?: return
            val pinned = store.pinnedKey(server)
            // The proof holds for the network it was made on (Session.stillValid).
            val net = session.network()
            val result =ServerIdentity.check(tvApi(server, { null }, { null }), pinned)
            if (session.server != server) return
            when (result) {
                is Check.Same -> {
                    if (session.network() != net) continue
                    return trusted(server, result.key, net)
                }
                is Check.NotPinned -> {
                    if (session.network() != net) continue
                    // Already signed in, on a server that has just gained its key: pinned now (step 4).
                    if (result.key != null && session.token != null) store.pin(server, result.key)
                    return trusted(server, result.key, net)
                }
                is Check.Changed, Check.BadProof -> {
                    if (pinned != null && follow(server, pinned)) continue
                    Log.w("ProtoFlix", "server key changed at its address: nothing sent")
                    proven = null
                    trust = Trust.Changed
                    settled = true
                    return
                }
                is Check.Unreachable -> {
                    if (pinned != null && follow(server, pinned)) continue
                    trust = Trust.Away
                    settled = true
                    delay(RETRY_MS)
                }
            }
        }
    }

    private fun trusted(server: String, key: String?, net: Any?) {
        proven = key?.let { server to it }
        session.verifiedOn = net
        session.verified = server
        trust = Trust.Trusted
        settled = true
    }

    /**
     * Looks on the local network for the server holding [pinned] (its announced fingerprint), and moves to its address
     * once it proved the key there. False when it is not found.
     */
    private suspend fun follow(from: String, pinned: String): Boolean {
        val fp = ServerIdentity.fingerprint(pinned) ?: return false
        val found = CompletableDeferred<FoundServer>()
        val search = withContext(Dispatchers.Main) {
            ServerSearch(context) { s -> if (s.fp == fp && s.url != from) found.complete(s) }.also { it.start() }
        }
        val server = try {
            withTimeoutOrNull(SEARCH_MS) { found.await() }
        } finally {
            withContext(Dispatchers.Main) { search.stop() }
        }
        if (server == null) return false
        val proof = ServerIdentity.check(tvApi(server.url, { null }, { null }), pinned)
        if (proof !is Check.Same || session.server != from) return false
        Log.i("ProtoFlix", "server followed to its new address")
        session.moveTo(server.url)
        return true
    }

    private val main = Handler(Looper.getMainLooper())

    private companion object {
        const val SEARCH_MS = 6_000L
        const val RETRY_MS = 15_000L
    }
}
