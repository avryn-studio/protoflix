package dev.protoflix.core.api

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AccountExportTest {
    /** A server that answers one status and body, and keeps what it was asked. */
    private class Server(val status: Int, val reply: String) : Http {
        val asked = mutableListOf<HttpRequest>()
        override suspend fun open(request: HttpRequest): HttpResponse {
            asked += request
            return object : HttpResponse {
                val bytes = reply.encodeToByteArray()
                var at = 0
                override val status = this@Server.status
                override fun header(name: String): String? = null
                override suspend fun read(buffer: ByteArray): Int {
                    if (at >= bytes.size) return -1
                    val n = minOf(buffer.size, bytes.size - at)
                    bytes.copyInto(buffer, 0, at, at + n)
                    at += n
                    return n
                }
                override fun close() {}
            }
        }
    }

    private fun api(server: Server) = Api("http://srv", { "tok" }, { null }, server, "mobile")

    /** A ready archive says its size and when it goes; a new one is asked with the password. */
    @Test
    fun anArchiveIsAskedWithThePasswordAndShownReady() = runTest {
        val ready = Wire.decodeFromString(AccountExport.serializer(),
            """{"state":"ready","size":2048,"ready_at":"2026-12-10T18:00:00Z","expires_at":"2026-12-17T18:00:00Z"}""")
        assertTrue(ready.ready)
        assertFalse(ready.preparing)
        assertEquals(2048, ready.size)

        val server = Server(202, """{"state":"preparing"}""")
        assertTrue(api(server).startAccountExport("secret").preparing)
        val sent = server.asked.single()
        assertEquals("POST" to "http://srv/api/v1/me/export", sent.method to sent.url)
        assertEquals("""{"password":"secret"}""", sent.body?.decodeToString())
        assertEquals("Bearer tok", sent.headers["Authorization"])
    }

    /** A wrong password comes back as its code, for the screen to say. */
    @Test
    fun aWrongPasswordIsRefused() = runTest {
        val e = assertFailsWith<ApiError> { api(Server(401, """{"code":"invalid_credentials"}""")).startAccountExport("nope") }
        assertEquals("invalid_credentials", e.code)
    }

    /** The archive comes whole, read as it comes; none ready is a refusal. */
    @Test
    fun theArchiveIsReadAsItComes() = runTest {
        val body = "PK" + "x".repeat(40_000)
        val server = Server(200, body)
        val got = api(server).accountArchive().use { it.readText() }
        assertEquals(body, got)
        assertEquals("http://srv/api/v1/me/export/archive", server.asked.single().url)
        assertFailsWith<ApiError> { api(Server(404, """{"code":"not_found"}""")).accountArchive() }
    }
}
