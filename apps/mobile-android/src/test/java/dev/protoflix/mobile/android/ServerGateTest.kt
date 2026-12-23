package dev.protoflix.mobile.android

import android.content.ContextWrapper
import com.sun.net.httpserver.HttpServer
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ProofWindow
import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.offline.Keeper
import dev.protoflix.mobile.Platform
import dev.protoflix.mobile.ServerPin
import dev.protoflix.mobile.Session
import dev.protoflix.mobile.Settings
import okhttp3.OkHttpClient
import okhttp3.Request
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
class ServerGateTest {
    private val announced = Announced()

    @After fun stop() = announced.stop()

    private val kept = Collections.synchronizedMap(mutableMapOf<String, String>())
    private val settings = object : Settings {
        override fun get(key: String) = kept[key]
        override fun set(key: String, value: String?) { if (value == null) kept.remove(key) else kept[key] = value }
    }

    private inline fun <reified T> stub(crossinline answer: (String) -> Any?): T =
        Proxy.newProxyInstance(T::class.java.classLoader, arrayOf(T::class.java)) { _, m, _ -> answer(m.name) } as T

    /** Whether the real server answers at its HTTPS address: this client then carries it there, as TLS would. */
    @Volatile private var awayAnswers = false
    private val bare = OkHttpClient.Builder().addInterceptor { chain ->
        val r = chain.request()
        if (awayAnswers && r.url.isHttps) chain.proceed(r.newBuilder().url(announced.url + r.url.encodedPath + "?" + r.url.encodedQuery).build())
        else chain.proceed(r)
    }.build()

    /** The app signed in at [server], which holds the announced server's key. */
    private inner class Phone(server: String) {
        init {
            kept["server"] = server
            kept["token"] = "session-token"
            ServerPin.write(settings, server, announced.key)
        }
        val session = Session(stub<Platform> { if (it == "getSettings") settings else if (it == "getKeeper") stub<Keeper> { null } else null })
        val gate = ServerGate(ContextWrapper(null), { settings }, { session }, bare,
            find = { found -> found(FoundServer("home", announced.url, ServerIdentity.fingerprint(announced.key))); {} },
            onMain = { it() })
        val client = gate.install(OkHttpClient.Builder())

        /** A page asks its server for something, with the session. */
        fun ask() = runCatching {
            client.newCall(Request.Builder().url(session.server + "/api/v1/me").header("Authorization", "Bearer " + session.token).build()).execute().use { it.code }
        }.getOrNull()

        /** Waits for [what]; far longer than it takes, for a busy machine. */
        fun until(what: () -> Boolean) {
            val end = System.currentTimeMillis() + 60_000
            while (!what()) { check(System.currentTimeMillis() < end) { "still at ${session.server}" }; Thread.sleep(20) }
        }

        /** The announced server was found and proven: moved to, or asked about. */
        fun found() = until { session.offered == announced.url || session.server == announced.url }
    }

    @Test
    fun httpsIsNotLeftForAnAnnouncedHttpAddress() {
        val phone = Phone(AWAY)
        phone.ask()
        phone.found()
        phone.ask()
        assertEquals("the session reached the announced address", emptyList<String>(), announced.secrets)
        assertEquals(AWAY, phone.session.server)
        assertEquals(announced.url, phone.session.offered)
    }

    @Test
    fun agreedAtHomeTheSessionFollows() {
        val phone = Phone(AWAY)
        phone.ask()
        phone.found()
        phone.session.agreeToMove()
        assertEquals(announced.url, phone.session.server)
        assertNull(phone.session.offered)
        assertEquals(200, phone.ask())
        assertEquals(listOf("/api/v1/me (secret)"), announced.secrets)
    }

    @Test
    fun refusedItIsNotAskedAgainOnThisNetwork() {
        val phone = Phone(AWAY)
        phone.ask()
        phone.found()
        phone.session.refuseToMove()
        phone.session.moved(announced.url)
        assertNull(phone.session.offered)
        assertEquals(AWAY, phone.session.server)
        phone.session.askAgain() // another network
        phone.session.moved(announced.url)
        assertEquals(announced.url, phone.session.offered)
    }

    /** One yes at home is not a yes everywhere: another plain address is asked about, and HTTPS comes back by itself. */
    @Test
    fun theHttpsAddressIsGoneBackTo() {
        val phone = Phone(AWAY)
        phone.session.moved(HOME)
        phone.session.agreeToMove()
        assertEquals(HOME, phone.session.server)
        phone.session.moved(announced.url)
        assertEquals(HOME, phone.session.server)
        assertEquals(announced.url, phone.session.offered)
        awayAnswers = true
        phone.ask()
        phone.until { phone.session.server == AWAY }
        assertEquals(AWAY, phone.session.server)
        assertNull(phone.session.offered)
        assertNull(phone.session.secure)
        assertEquals(emptyList<String>(), announced.secrets)
    }

    @Test
    fun aServerKnownOverHttpIsStillFollowed() {
        val phone = Phone(HOME)
        phone.ask()
        phone.found()
        assertEquals(announced.url, phone.session.server)
        assertNull(phone.session.offered)
        assertEquals(200, phone.ask())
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
