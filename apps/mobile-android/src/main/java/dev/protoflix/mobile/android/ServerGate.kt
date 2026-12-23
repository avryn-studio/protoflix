package dev.protoflix.mobile.android

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.Handler
import android.os.Looper
import android.util.Log
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.originOf
import dev.protoflix.core.discovery.ProofWindow
import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.discovery.ServerIdentity.Check
import dev.protoflix.core.discovery.ServerFinder
import dev.protoflix.core.discovery.lookForServers
import dev.protoflix.mobile.ServerPin
import dev.protoflix.mobile.Session
import dev.protoflix.mobile.Settings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import java.io.IOException

/**
 * Nothing leaves for the saved server before it proves who it is (audit V1, 6.6). Whoever holds its address (a new
 * lease of the router, a device put on the Wi-Fi) would otherwise receive the session's token, the device's secret or
 * a typed password: every request of the app goes through this one OkHttp client, and this interceptor holds any
 * request for the saved server's origin until the server signed a fresh nonce with the key pinned at the first contact.
 *
 * Checked again whenever core's [ProofWindow] stops counting the last proof: on another network, after any broken
 * connection to the server (a device taking its address has to break them; seen on the emulator, 2026-12-11, a proof
 * kept for the network alone let a request with the token reach a server put in the old one's place), and after five
 * minutes at most. Just before a request leaves, the window proves the server again when OkHttp retries a broken
 * connection or a credential would go with no proof that counts. A server that has
 * no key yet (older than it) is let through and pinned once it has one. Another key, a bad proof, or no key where one
 * was pinned: the request fails without being sent, [Session.changed] says it on screen, and the phone looks for its
 * server on the local network by the fingerprint it announces, in case it only changed address.
 *
 * A key that changed on purpose (ADR 0066) is not a change of server: when the server's signed succession leads from the
 * pinned key to the one it proves, the new key is pinned and the requests go on, signed in, with nothing on screen.
 *
 * What it does not stop: a man in the middle relaying to the real server over plain HTTP. HTTPS remains the fix, so a
 * server known over HTTPS is never followed to a plain HTTP address without the person's agreement ([Session.moved]).
 */
class ServerGate(
    private val context: Context,
    private val settings: () -> Settings,
    private val session: () -> Session,
    private val bare: OkHttpClient,
    private val find: ServerFinder = { lookForServers(context, it) },
    private val onMain: (() -> Unit) -> Unit = { Handler(Looper.getMainLooper()).post(it) },
) : Interceptor {
    private val lock = Any()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /**
     * How long a proof counts (core's [ProofWindow]), for the saved server's origin on the phone's network of the moment.
     * The network is read at each request, not learnt from a callback: a request leaving on a new network before the
     * system says so is held too.
     */
    val window = ProofWindow()
    private val networks by lazy { context.getSystemService(ConnectivityManager::class.java) }

    /** [origin] on the phone's network of the moment. */
    private fun here(origin: String?) = origin?.let { "$it|${runCatching { networks?.activeNetwork }.getOrNull()}" }
    /** The origin that last failed its proof, and when. */
    @Volatile private var failed: Pair<String, Long>? = null
    @Volatile private var lookingSince = 0L

    /** Another network: the address may now lead somewhere else (also caught at the next request, see [here]). */
    fun watch() {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) = moved()
                override fun onLost(network: Network) = moved()
                private fun moved() {
                    window.lose()
                    onMain { session().askAgain() }
                }
            })
        }.onFailure { Log.w("ProtoFlix", "network changes not watched", it) }
    }

    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val server = settings()["server"] ?: return chain.proceed(request)
        val origin = originOf(server)
        if (origin == null || originOf(request.url.toString()) != origin || request.url.encodedPath == INFO) {
            // A credential for an address that is no longer the saved server's (an Api kept from before the server
            // moved, a background check started then): never sent where nothing was proven.
            if (origin != null && (request.header("Authorization") != null || request.header("X-Device-Secret") != null)) {
                throw NotTheSameServer()
            }
            return chain.proceed(request)
        }
        if (!proven(origin)) synchronized(lock) { if (!proven(origin)) prove(server, origin) }
        return chain.proceed(request)
    }

    private fun proven(origin: String) = here(origin)?.let(window::holds) == true

    /** The server at [origin] proved itself, on the network of the moment. */
    private fun markProven(origin: String?) {
        here(origin)?.let(window::proven)
        if (session().offered != null) onMain { session().stopAsking() }
    }

    /** The app's client: this gate, then the window over every connection to the saved server. */
    fun install(builder: OkHttpClient.Builder): OkHttpClient =
        window.install(builder.addInterceptor(this), { settings()["server"] }, ::proveNow).build()

    /** For the window, just before a request leaves: the saved server proven again, or not. */
    private fun proveNow(): Boolean {
        val server = settings()["server"] ?: return false
        val origin = originOf(server) ?: return false
        return runCatching { synchronized(lock) { prove(server, origin) } }.isSuccess
    }

    /** Proves the server at [server], or throws: the request is then never sent. */
    private fun prove(server: String, origin: String) {
        if (session().changed) throw NotTheSameServer()
        // Refused or unreachable a moment ago: the requests waiting behind fail at once rather than each asking again.
        failed?.let { (at, since) -> if (at == origin && System.currentTimeMillis() - since < RETRY_AFTER_MS) throw ServerNotProven() }
        val pinned = ServerPin.read(settings(), server)
        when (val check = runBlocking { ServerIdentity.check(probe(server), pinned) }) {
            is Check.Same -> markProven(origin)
            is Check.Succeeded -> {
                // The same server, its key rotated and signed over by the old one: the new key is pinned in its place.
                Log.i("ProtoFlix", "server key succeeded by a signed rotation: new key pinned")
                ServerPin.write(settings(), server, check.key)
                markProven(origin)
            }
            is Check.NotPinned -> {
                // The first contact, or a server that just gained its key: pinned now, before anything is sent.
                check.key?.let { ServerPin.write(settings(), server, it) }
                markProven(origin)
            }
            is Check.Changed, Check.BadProof -> {
                Log.w("ProtoFlix", "server at the saved address is not the pinned one: $check")
                failed = origin to System.currentTimeMillis()
                onMain { session().changed = true }
                pinned?.let { look(server, it) }
                throw NotTheSameServer()
            }
            is Check.Unreachable -> {
                Log.w("ProtoFlix", "server not proven: unreachable", check.cause)
                failed = origin to System.currentTimeMillis()
                pinned?.let { look(server, it) }
                throw ServerNotProven(check.cause)
            }
        }
    }

    /**
     * The server may only have changed address (a new lease): looked for on the local network by the fingerprint it
     * announces, proven again there, and followed. Once a minute at most, for 15 seconds. A few servers announcing
     * another fingerprint are asked too: one whose key rotated (ADR 0066) announces its new key, and only its signed
     * succession from the pinned one can tell; it is then pinned at its new address. The HTTPS address left for a
     * plain HTTP one is tried too, and gone back to when the server proves itself there.
     */
    private fun look(server: String, pinned: String) {
        val fp = ServerIdentity.fingerprint(pinned) ?: return
        val now = System.currentTimeMillis()
        if (now - lookingSince < LOOK_EVERY_MS) return
        lookingSince = now
        session().secure?.let { scope.launch { follow(server, pinned, it) {} } }
        onMain {
            var others = 0
            var stop = {}
            stop = find { found ->
                if (originOf(found.url) == originOf(server)) return@find
                if (found.fp != fp && others++ >= MAX_OTHERS) return@find
                scope.launch { follow(server, pinned, found.url) { stop() } }
            }
            scope.launch { delay(LOOK_FOR_MS); stop() }
        }
    }

    /** Moves from [server] to [to] once the [pinned] server proved itself there; [onProven] first, on the main thread. */
    private suspend fun follow(server: String, pinned: String, to: String, onProven: () -> Unit) {
        val check = ServerIdentity.check(probe(to), pinned)
        if (check !is Check.Same && check !is Check.Succeeded) return
        onMain {
            onProven()
            if (settings()["server"] != server) return@onMain
            if (!session().moved(to)) return@onMain
            Log.i("ProtoFlix", "pinned server followed to its new address")
            if (check is Check.Succeeded) {
                Log.i("ProtoFlix", "server key succeeded by a signed rotation: new key pinned")
                ServerPin.write(settings(), to, check.key)
            }
            failed = null
            markProven(originOf(to))
            session().changed = false
        }
    }

    /** The public route, through the client without this gate, and never with a token. */
    private fun probe(url: String) = Api(url, { null }, { null }, OkHttpTransport(bare), "android-mobile")

    /** Another server than the pinned one answers at the address. */
    class NotTheSameServer : IOException("not the pinned server")

    /** The server could not prove who it is (unreachable): nothing sent, try again later. */
    class ServerNotProven(cause: Throwable? = null) : IOException("server not proven", cause)

    private companion object {
        const val INFO = "/api/v1/server/info"
        const val RETRY_AFTER_MS = 3_000L
        const val LOOK_EVERY_MS = 60_000L
        const val LOOK_FOR_MS = 15_000L
        /** Servers announcing another fingerprint asked at most, one search. */
        const val MAX_OTHERS = 4
    }
}
