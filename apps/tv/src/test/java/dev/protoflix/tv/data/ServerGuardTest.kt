package dev.protoflix.tv.data

import android.content.ContextWrapper
import android.content.SharedPreferences
import com.sun.net.httpserver.HttpServer
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ProofWindow
import dev.protoflix.core.discovery.ServerIdentity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.net.InetSocketAddress
import java.security.KeyPairGenerator
import java.security.Signature
import java.util.Base64
import java.util.Collections
import java.lang.reflect.Proxy

/** Audit of December 2026, D1: a server known over HTTPS is not followed to a plain HTTP address on an announcement. */
class ServerGuardTest {
    private val announced = Announced()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    @After fun stop() { scope.cancel(); announced.stop() }

    /** Android's preferences, in memory. */
    private val prefs: SharedPreferences = run {
        val kept = Collections.synchronizedMap(mutableMapOf<String, Any?>())
        lateinit var editor: SharedPreferences.Editor
        editor = Proxy.newProxyInstance(javaClass.classLoader, arrayOf(SharedPreferences.Editor::class.java)) { _, m, a ->
            when (m.name) {
                "remove" -> { kept.remove(a[0]); editor }
                "apply" -> null
                "commit" -> true
                else -> { if (a[1] == null) kept.remove(a[0]) else kept[a[0] as String] = a[1]; editor }
            }
        } as SharedPreferences.Editor
        Proxy.newProxyInstance(javaClass.classLoader, arrayOf(SharedPreferences::class.java)) { _, m, a ->
            if (m.name == "edit") editor else kept[a[0]] ?: a[1]
        } as SharedPreferences
    }

    @Volatile private var awayAnswers = false

    /** The TV signed in at [server], which holds the announced server's key. */
    private inner class Tv(server: String) {
        private val context = object : ContextWrapper(null) {
            override fun getSharedPreferences(name: String?, mode: Int) = prefs
        }
        val store = Store(context).also { it.server = server; it.token = "session-token"; it.pin(server, announced.key) }
        val session = Session(store)
        val guard = ServerGuard(context, session, store, scope,
            find = { found -> found(FoundServer("home", announced.url, ServerIdentity.fingerprint(announced.key))); {} },
            // The real server at its HTTPS address, when it answers there: carried to it, as TLS would.
            probe = { probeApi(if (awayAnswers && it == AWAY) announced.url else it) })
        init { guard.watchNetwork(); guard.recheck() }

        fun ask() = runBlocking { withTimeoutOrNull(2_000) { runCatching { session.api?.me() }.getOrNull()?.id } }

        /** Waits for [what]; far longer than it takes, for a busy machine: the search alone may start over after 15 s. */
        fun until(what: () -> Boolean) {
            val end = System.currentTimeMillis() + 60_000
            while (!what()) { check(System.currentTimeMillis() < end) { "still ${guard.trust} at ${session.server}" }; Thread.sleep(20) }
        }

        /** The announced server was found and proven: moved to, or asked about. */
        fun found() = until { session.offered == announced.url || session.server == announced.url }
        fun trusted() = until { guard.trust == Trust.Trusted }
    }

    @Test
    fun httpsIsNotLeftForAnAnnouncedHttpAddress() {
        val tv = Tv(AWAY)
        tv.found()
        tv.ask()
        assertEquals("the session reached the announced address", emptyList<String>(), announced.secrets)
        assertEquals(AWAY, tv.session.server)
        assertEquals(announced.url, tv.session.offered)
    }

    @Test
    fun agreedAtHomeTheSessionFollows() {
        val tv = Tv(AWAY)
        tv.found()
        tv.guard.agreeToMove()
        tv.trusted()
        assertEquals(announced.url, tv.session.server)
        assertNull(tv.session.offered)
        assertEquals("u1", tv.ask())
        assertEquals(listOf("/api/v1/me (secret)"), announced.secrets)
    }

    @Test
    fun refusedItIsNotAskedAgainOnThisNetwork() {
        val tv = Tv(AWAY)
        tv.found()
        tv.session.refuseToMove()
        tv.guard.recheck(force = true)
        tv.until { tv.guard.trust == Trust.Away }
        assertEquals(Trust.Away, tv.guard.trust)
        assertNull(tv.session.offered)
        assertEquals(AWAY, tv.session.server)
        tv.guard.retry()
        tv.found()
        assertEquals(announced.url, tv.session.offered)
    }

    /** One yes at home is not a yes everywhere: another plain address is asked about, and HTTPS comes back by itself. */
    @Test
    fun theHttpsAddressIsGoneBackTo() {
        val tv = Tv(AWAY)
        tv.found()
        tv.session.moveTo(HOME, agreed = true)
        tv.guard.retry()
        tv.found()
        assertEquals(HOME, tv.session.server)
        assertEquals(announced.url, tv.session.offered)
        awayAnswers = true
        tv.guard.retry()
        tv.trusted()
        assertEquals(AWAY, tv.session.server)
        assertEquals(Trust.Trusted, tv.guard.trust)
        assertNull(tv.session.offered)
        assertNull(tv.store.secure)
        assertEquals(emptyList<String>(), announced.secrets)
    }

    @Test
    fun aServerKnownOverHttpIsStillFollowed() {
        val tv = Tv(HOME)
        tv.found()
        tv.trusted()
        assertEquals(announced.url, tv.session.server)
        assertNull(tv.session.offered)
        assertEquals("u1", tv.ask())
    }

    private companion object {
        /** The HTTPS address, where nothing answers. */
        const val AWAY = "https://127.0.0.1:1"
        /** A plain HTTP address, where nothing answers either. */
        const val HOME = "http://127.0.0.1:1"
    }
}

/**
 * What answers at the announced address: it proves the pinned key, as the real server does at home, and as a device
 * relaying the question to the real server does on someone else's Wi-Fi. Nothing tells them apart from here.
 */
private class Announced {
    val asked: MutableList<String> = Collections.synchronizedList(mutableListOf())
    private val pair = KeyPairGenerator.getInstance("Ed25519").generateKeyPair()
    val key = "ed25519:" + Base64.getEncoder().encodeToString(pair.public.encoded.takeLast(32).toByteArray())
    private val http: HttpServer = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0).apply {
        createContext("/") { ex ->
            val secret = ex.requestHeaders.containsKey("Authorization") || ex.requestHeaders.containsKey("X-Device-Secret")
            asked += ex.requestURI.path + if (secret) " (secret)" else ""
            val body = if (ex.requestURI.path == ProofWindow.INFO) {
                val nonce = Base64.getUrlDecoder().decode(ex.requestURI.query.substringAfter("nonce="))
                val sig = Signature.getInstance("Ed25519").run {
                    initSign(pair.private)
                    update(ServerIdentity.PROOF_PREFIX.encodeToByteArray() + nonce)
                    Base64.getUrlEncoder().withoutPadding().encodeToString(sign())
                }
                """{"name":"t","api_version":"1","key":"$key","proof":"$sig"}"""
            } else """{"id":"u1"}"""
            val bytes = body.toByteArray()
            ex.responseHeaders.add("Content-Type", "application/json")
            ex.sendResponseHeaders(200, bytes.size.toLong())
            ex.responseBody.use { it.write(bytes) }
        }
        start()
    }
    val url = "http://127.0.0.1:${http.address.port}"
    val secrets get() = asked.toList().filter { it.endsWith("(secret)") }
    fun stop() = http.stop(0)
}
