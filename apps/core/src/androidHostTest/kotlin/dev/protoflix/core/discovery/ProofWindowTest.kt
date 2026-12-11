package dev.protoflix.core.discovery

import com.sun.net.httpserver.HttpServer
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.IOException
import java.net.InetSocketAddress
import java.security.KeyPairGenerator
import java.security.Signature
import java.util.Base64
import java.util.Collections
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Audit V1, 6.6: how long a proof of the server counts, and what reaches a server put at the old one's address. */
class ProofWindowTest {
    @Test
    fun aProofHoldsForItsPlaceAndFiveMinutes() {
        var t = 0L
        val w = ProofWindow(now = { t })
        assertFalse(w.valid)
        w.proven("http://srv|wifi")
        assertTrue(w.holds("http://srv|wifi"))
        assertFalse(w.holds("http://srv|ethernet"))
        t = ProofWindow.LASTS_MS - 1
        assertTrue(w.holds("http://srv|wifi"))
        t = ProofWindow.LASTS_MS
        assertFalse(w.holds("http://srv|wifi"))
        assertFalse(w.valid)
    }

    @Test
    fun losingItTellsTheAppOnce() {
        val w = ProofWindow()
        var told = 0
        w.onLost = { told++ }
        w.lose()
        assertEquals(0, told)
        w.proven("x")
        w.lose()
        w.lose()
        assertEquals(1, told)
        assertFalse(w.valid)
    }

    /** A ProtoFlix server as far as the check goes: its own Ed25519 key, and every route it is asked written down. */
    private class FakeServer(port: Int) {
        val asked: MutableList<String> = Collections.synchronizedList(mutableListOf())
        private val pair = KeyPairGenerator.getInstance("Ed25519").generateKeyPair()
        val key = "ed25519:" + Base64.getEncoder().encodeToString(pair.public.encoded.takeLast(32).toByteArray())
        val http: HttpServer = HttpServer.create(InetSocketAddress("127.0.0.1", port), 0).apply {
            createContext("/") { ex ->
                asked += ex.requestMethod + " " + ex.requestURI.path + if (ex.requestHeaders.containsKey("Authorization")) " (token)" else ""
                val body = when (ex.requestURI.path) {
                    ProofWindow.INFO -> {
                        val nonce = Base64.getUrlDecoder().decode(ex.requestURI.query.substringAfter("nonce="))
                        val sig = Signature.getInstance("Ed25519").run {
                            initSign(pair.private)
                            update(ServerIdentity.PROOF_PREFIX.encodeToByteArray() + nonce)
                            Base64.getUrlEncoder().withoutPadding().encodeToString(sign())
                        }
                        """{"name":"t","api_version":"1","key":"$key","proof":"$sig"}"""
                    }
                    "/api/v1/events" -> null
                    else -> """{"id":"u1"}"""
                }
                ex.responseHeaders.add("Content-Type", "application/json")
                if (body == null) {
                    // A stream that stays open, as the remote's events do, until the server goes away.
                    ex.sendResponseHeaders(200, 0)
                    ex.responseBody.write("data: hello\n\n".toByteArray())
                    ex.responseBody.flush()
                    return@createContext
                }
                val bytes = body.toByteArray()
                ex.sendResponseHeaders(200, bytes.size.toLong())
                ex.responseBody.use { it.write(bytes) }
            }
            start()
        }
    }

    /** A client and its prover against [origin], pinning the first key it sees, as the apps do. */
    private class Guarded(origin: String) {
        val window = ProofWindow()
        var pinned: String? = null
        private val bare = OkHttpClient.Builder().readTimeout(5, TimeUnit.SECONDS).retryOnConnectionFailure(true).build()
        private val prove = {
            when (val c = runBlocking { ServerIdentity.check(Api(origin, { null }, { null }, OkHttpTransport(bare), "test"), pinned) }) {
                is ServerIdentity.Check.Same -> true.also { window.proven(origin) }
                is ServerIdentity.Check.NotPinned -> true.also { pinned = c.key; window.proven(origin) }
                else -> false
            }
        }
        val client: OkHttpClient = window.install(bare.newBuilder(), { origin }, prove).build()
    }

    /**
     * No failure to see: the server goes away between two requests, its idle connection is dropped from the pool without
     * a word, and another takes the address while the proof is fresh. The next request opens a new connection, and a new
     * connection is proven first.
     */
    @Test
    fun aNewConnectionIsProvenFirstEvenWithAFreshProof() {
        val first = FakeServer(0)
        val port = first.http.address.port
        val origin = "http://127.0.0.1:$port"
        val g = Guarded(origin)
        fun ask(path: String) = Request.Builder().url(origin + path).build()

        g.client.newCall(ask("/api/v1/me")).execute().use { assertEquals(200, it.code) }
        first.http.stop(0)
        // The idle connection leaves the pool quietly, as OkHttp does after a while: no failure is ever seen.
        g.client.connectionPool.evictAll()
        assertTrue(g.window.valid)

        val second = FakeServer(port)
        try {
            assertFailsWith<ProofWindow.NotProven> { g.client.newCall(ask("/api/v1/stream/abc/master.m3u8")).execute().close() }
            assertEquals(listOf("GET ${ProofWindow.INFO}"), second.asked.toList())
        } finally {
            second.http.stop(0)
        }
    }

    /** Requests on a connection already proven go at once: one proof for many requests. */
    @Test
    fun oneProofServesTheConnection() {
        val server = FakeServer(0)
        val origin = "http://127.0.0.1:${server.http.address.port}"
        val g = Guarded(origin)
        try {
            repeat(3) { g.client.newCall(Request.Builder().url("$origin/api/v1/me").build()).execute().use { assertEquals(200, it.code) } }
            assertEquals(1, server.asked.count { it.startsWith("GET ${ProofWindow.INFO}") })
            assertEquals(3, server.asked.count { it.startsWith("GET /api/v1/me") })
        } finally {
            server.http.stop(0)
        }
    }

    /**
     * The case seen on the emulator (2026-12-11): a server signed in, a stream open to it, then another server put at
     * the same address. The other one must receive nothing but `GET /server/info`.
     */
    @Test
    fun anotherServerAtTheSameAddressOnlyHearsTheKeyCheck() {
        val first = FakeServer(0)
        val port = first.http.address.port
        val origin = "http://127.0.0.1:$port"
        val bare = OkHttpClient.Builder().readTimeout(5, TimeUnit.SECONDS).retryOnConnectionFailure(true).build()
        val window = ProofWindow()
        var pinned: String? = null
        val prove = {
            when (val c = runBlocking { ServerIdentity.check(Api(origin, { null }, { null }, OkHttpTransport(bare), "test"), pinned) }) {
                is ServerIdentity.Check.Same -> true.also { window.proven(origin) }
                is ServerIdentity.Check.NotPinned -> true.also { pinned = c.key; window.proven(origin) }
                else -> false
            }
        }
        val client = window.install(bare.newBuilder(), { origin }, prove).build()
        fun ask(path: String) = Request.Builder().url(origin + path).header("Authorization", "Bearer secret").build()

        // Signed in: the first request proves the server and pins its key, then goes.
        client.newCall(ask("/api/v1/me")).execute().use { assertEquals(200, it.code) }
        assertEquals(first.key, pinned)
        assertEquals(listOf("GET ${ProofWindow.INFO}", "GET /api/v1/me (token)"), first.asked.toList())

        // A stream stays open; the server goes away and the stream breaks: the proof is lost.
        val stream = client.newCall(ask("/api/v1/events")).execute()
        val source = stream.body.source()
        source.readUtf8Line()
        first.http.stop(0)
        assertFailsWith<IOException> { while (true) source.readUtf8Line() ?: throw IOException("ended") }
        stream.close()
        assertFalse(window.valid)

        // Another server, another key, the same address.
        val second = FakeServer(port)
        try {
            assertFailsWith<ProofWindow.NotProven> { client.newCall(ask("/api/v1/remote/devices")).execute().close() }
            assertEquals(listOf("GET ${ProofWindow.INFO}"), second.asked.toList())
        } finally {
            second.http.stop(0)
        }
    }
}
