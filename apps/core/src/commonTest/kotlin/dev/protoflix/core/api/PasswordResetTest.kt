package dev.protoflix.core.api

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class PasswordResetTest {
    /** Dashes, spaces, case and a link's address before `#` do not matter. */
    @Test
    fun aCodeIsReadAsTheServerReadsIt() {
        assertEquals("K7QM2XPA9RTV", normalizeResetCode(" k7qm-2xpa 9rtv "))
        assertEquals("K7QM2XPA9RTV", normalizeResetCode("https://srv/mot-de-passe#K7QM-2XPA-9RTV"))
        assertEquals(RESET_CODE_LENGTH, normalizeResetCode("K7QM-2XPA-9RTV").length)
        assertEquals("K7QM-2XPA-9RTV", groupResetCode("k7qm2xpa9rtv"))
    }

    /** A server that answers one body, and keeps what it was asked. */
    private class Server(val reply: String) : Http {
        val asked = mutableListOf<Triple<String, String, String?>>()
        override suspend fun open(request: HttpRequest): HttpResponse {
            asked += Triple(request.method, request.url.substringAfter("http://srv"), request.body?.decodeToString())
            return object : HttpResponse {
                val bytes = reply.encodeToByteArray()
                var done = false
                override val status = 200
                override fun header(name: String): String? = null
                override suspend fun read(buffer: ByteArray): Int {
                    if (done) return -1
                    done = true
                    bytes.copyInto(buffer)
                    return bytes.size
                }
                override fun close() {}
            }
        }
    }

    /** The caller's password goes only once the server asked for it: an older server refuses the field. */
    @Test
    fun theAdministratorsPasswordGoesOnlyWhenAsked() = runTest {
        val server = Server("""{"code":"K7QM2XPA9RTV","expires_at":"2026-12-11T10:00:00Z","path":""}""")
        val api = Api("http://srv", { null }, { null }, server, "mobile")
        api.createPasswordReset("acc_1")
        api.createPasswordReset("acc_1", "secret phrase")
        assertEquals(listOf(null, """{"password":"secret phrase"}"""), server.asked.map { it.third })
        val invites = Server("""{"id":"inv_1","role":"admin"}""")
        val other = Api("http://srv", { null }, { null }, invites, "mobile")
        runCatching { other.invite("admin") }
        runCatching { other.invite("admin", "secret phrase") }
        assertEquals(listOf("""{"role":"admin"}""", """{"role":"admin","password":"secret phrase"}"""), invites.asked.map { it.third })
    }

    /** The code goes out as the server reads it, and the account it opens comes back. */
    @Test
    fun lookupSendsTheCleanCode() = runTest {
        val server = Server("""{"email":"a@b.c","display_name":"Ana","expires_at":"2026-12-11T10:00:00Z"}""")
        val info = Api("http://srv", { null }, { null }, server, "mobile").lookupPasswordReset("k7qm-2xpa-9rtv")
        assertEquals("Ana", info.display_name)
        val (method, path, body) = server.asked.single()
        assertEquals("POST" to "/api/v1/auth/password-resets/lookup", method to path)
        assertEquals("""{"code":"K7QM2XPA9RTV"}""", body)
    }

    /** The new password, with this device, for a session in a token. */
    @Test
    fun redeemSignsThisDeviceIn() = runTest {
        val server = Server("""{"account":{"id":"acc_1","display_name":"Ana"},"token":"t"}""")
        val reply = Api("http://srv", { null }, { null }, server, "mobile").redeemPasswordReset("K7QM 2XPA 9RTV", "longenough", DeviceInfo("Pixel", "android"))
        assertEquals("t", reply.token)
        val body = server.asked.single().third.orEmpty()
        assertTrue("\"code\":\"K7QM2XPA9RTV\"" in body && "\"session_mode\":\"token\"" in body && "\"client\":\"android\"" in body, body)
    }
}
