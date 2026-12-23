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
import dev.protoflix.core.api.Api
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.discovery.ServerIdentity.Check
import dev.protoflix.core.discovery.ServerFinder
import dev.protoflix.core.discovery.lookForServers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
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
 * A key that changed on purpose (ADR 0066) is followed: when the server's signed succession leads from the pinned key
 * to the one it now proves, the TV pins the new one and carries on, signed in, with nothing to show.
 *
 * Limit: this stops a device that took the address. It does not stop a man in the middle relaying to the real server
 * over plain HTTP: HTTPS does, so a server known over HTTPS is never followed to a plain HTTP address without the
 * viewer's agreement ([Session.moveTo]).
 */
class ServerGuard(
    private val context: Context,
    private val session: Session,
    private val store: Store,
    private val scope: CoroutineScope,
    private val find: ServerFinder = { lookForServers(context, it) },
    private val probe: (String) -> Api = ::probeApi,
) {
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
        store.secure = null
        session.askAgain()
        session.signedOut()
        recheck()
    }

    /** The viewer agrees to the plain HTTP address offered. The server proves itself there again before anything is sent. */
    fun agreeToMove() {
        session.moveTo(session.offered ?: return, agreed = true)
        recheck(force = true)
    }

    /** "Try again", from the screen of a changed server. */
    fun retry() {
        session.askAgain()
        recheck(force = true)
    }

    /** Checks again whenever the TV joins another network (Wi-Fi to Ethernet, another access point). */
    fun watchNetwork() {
        session.onNetworkMoved = { main.post { recheck() } }
        proofOrigin = { session.server }
        proveNow = ::proveNow
        // A broken connection to the server: checked again before anything else is sent.
        Proof.onLost = { main.post { recheck() } }
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return
        session.network = { runCatching { cm.activeNetwork }.getOrNull() }
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    main.post {
                        val before = lastNetwork
                        lastNetwork = network
                        if (before != null && before != network) retry()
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
            val result = ServerIdentity.check(probe(server), pinned)
            if (session.server != server) return
            when (result) {
                is Check.Same -> {
                    if (session.network() != net) continue
                    return trusted(server, result.key, net)
                }
                is Check.Succeeded -> {
                    if (session.network() != net) continue
                    // The same server, its key rotated and signed over by the old one (ADR 0066): the new one is pinned.
                    Log.i("ProtoFlix", "server key succeeded by a signed rotation: new key pinned")
                    store.pin(server, result.key)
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

    /**
     * For the proof's window, just before a request leaves when the last proof no longer counts (OkHttp retrying a
     * broken connection, a credential after five minutes): the server proves its pinned key now, or the request fails
     * unsent. Only what [run] accepts without looking elsewhere; the rest is left to [recheck].
     */
    private fun proveNow(): Boolean {
        val server = session.server ?: return false
        val pinned = store.pinnedKey(server)
        val net = session.network()
        val ok = when (val r = runBlocking { ServerIdentity.check(probe(server), pinned) }) {
            is Check.Same -> true.also { trusted(server, r.key, net) }
            is Check.Succeeded -> true.also { store.pin(server, r.key); trusted(server, r.key, net) }
            is Check.NotPinned -> true.also {
                if (r.key != null && session.token != null) store.pin(server, r.key)
                trusted(server, r.key, net)
            }
            else -> false
        }
        if (!ok) main.post { recheck(force = true) }
        return ok
    }

    private fun trusted(server: String, key: String?, net: Any?) {
        Proof.proven(server)
        session.stopAsking()
        proven = key?.let { server to it }
        session.verifiedOn = net
        session.verified = server
        trust = Trust.Trusted
        settled = true
    }

    /**
     * Looks on the local network for the server holding [pinned], or a key that succeeded it (ADR 0066), and moves to
     * its address once it proved it there. Besides the announcement with the pinned fingerprint, a few other ProtoFlix
     * servers found are asked too: a server whose key rotated announces the new key's fingerprint, and only its
     * signed succession can tell. The HTTPS address left for a plain HTTP one is tried first. False when none is
     * found, or when the viewer must agree first.
     */
    private suspend fun follow(from: String, pinned: String): Boolean {
        store.secure?.let { https ->
            val proof = ServerIdentity.check(probe(https), pinned)
            if (proof is Check.Same || proof is Check.Succeeded) return move(from, https, proof)
        }
        if (session.asked) return false
        val fp = ServerIdentity.fingerprint(pinned) ?: return false
        val found = Channel<FoundServer>(Channel.UNLIMITED)
        val stop = find { s -> if (s.url != from) found.trySend(s) }
        val moved = try {
            withTimeoutOrNull(SEARCH_MS + CHECK_MS) {
                var others = 0
                for (next in found) {
                    // Another fingerprint may be a key that succeeded the pinned one: a few of them are asked too.
                    if (next.fp != fp && others++ >= MAX_OTHERS) continue
                    val proof = ServerIdentity.check(probe(next.url), pinned)
                    if (proof is Check.Same || proof is Check.Succeeded) return@withTimeoutOrNull next to proof
                }
                null
            }
        } finally {
            found.close()
            stop()
        }
        val (server, proof) = moved ?: return false
        return move(from, server.url, proof)
    }

    private fun move(from: String, to: String, proof: Check): Boolean {
        if (session.server != from || !session.moveTo(to)) return false
        Log.i("ProtoFlix", "server followed to its new address")
        if (proof is Check.Succeeded) {
            Log.i("ProtoFlix", "server key succeeded by a signed rotation: new key pinned")
            store.pin(to, proof.key)
        }
        return true
    }

    private val main = Handler(Looper.getMainLooper())

    private companion object {
        const val SEARCH_MS = 6_000L
        /** For the proofs asked of the servers found, after the search. */
        const val CHECK_MS = 4_000L
        /** Servers announcing another fingerprint asked at most, one search. */
        const val MAX_OTHERS = 4
        const val RETRY_MS = 15_000L
    }
}
