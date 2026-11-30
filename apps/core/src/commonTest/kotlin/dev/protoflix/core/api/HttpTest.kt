package dev.protoflix.core.api

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class HttpTest {
    @Test
    fun formEncodingIsJavas() {
        // Expected values from java.net.URLEncoder.encode(s, "UTF-8").
        assertEquals("a+b", formEncode("a b"))
        assertEquals("%C3%A9t%C3%A9", formEncode("été"))
        assertEquals("a.b-c*d_e", formEncode("a.b-c*d_e"))
        assertEquals("%2F%3F%26%3D%2B%7E", formEncode("/?&=+~"))
        assertEquals("%F0%9F%8E%AC", formEncode("🎬"))
    }

    @Test
    fun originDropsPathAndDefaultPort() {
        assertEquals("http://192.168.1.134:8097", originOf("http://192.168.1.134:8097/api"))
        assertEquals("https://media.example", originOf("HTTPS://Media.Example:443/"))
        assertEquals("http://media.example", originOf("http://user@media.example:80"))
        assertEquals("http://[fd00::1]:8096", originOf("http://[fd00::1]:8096"))
        assertEquals("http://[fd00::1]", originOf("http://[fd00::1]/"))
        assertNull(originOf("ftp://media.example"))
        assertNull(originOf("media.example"))
    }

    private class Fake(val status: Int, val body: String, val headers: Map<String, String> = emptyMap()) : Http {
        val sent = mutableListOf<HttpRequest>()
        override suspend fun open(request: HttpRequest): HttpResponse {
            sent += request
            val bytes = body.encodeToByteArray()
            return object : HttpResponse {
                var at = 0
                override val status = this@Fake.status
                override fun header(name: String) = headers[name]
                override suspend fun read(buffer: ByteArray): Int {
                    if (at >= bytes.size) return -1
                    val n = minOf(buffer.size, bytes.size - at, 3) // small reads, as a network gives them
                    bytes.copyInto(buffer, 0, at, at + n)
                    at += n
                    return n
                }
                override fun close() {}
            }
        }
    }

    @Test
    fun clientSendsTokenAndReadsJson() = runTest {
        val http = Fake(200, """{"items":[{"id":"it_1","title":"Été","kind":"movie","extra":1}],"next_cursor":null}""")
        val api = Api("http://srv:8096/", { "tok" }, { null }, http, "mobile")
        val page = api.search("été")
        assertEquals("Été", page.items.single().title)
        val r = http.sent.single()
        assertEquals("GET", r.method)
        assertEquals("http://srv:8096/api/v1/search?q=%C3%A9t%C3%A9&limit=40", r.url)
        assertEquals("Bearer tok", r.headers["Authorization"])
        assertNull(r.headers["Origin"])
    }

    @Test
    fun withoutTokenTheOriginIsSent() = runTest {
        val http = Fake(200, """{"name":"x"}""")
        Api("http://srv:8096", { null }, { null }, http, "tv").serverInfo()
        assertEquals("http://srv:8096", http.sent.single().headers["Origin"])
    }

    @Test
    fun refusalCarriesTheServersCode() = runTest {
        val http = Fake(409, """{"code":"subtitles_unavailable"}""", mapOf("Retry-After" to "7"))
        val e = assertFailsWith<ApiError> { Api("http://srv", { "t" }, { null }, http, "tv").me() }
        assertEquals(409, e.status)
        assertEquals("subtitles_unavailable", e.code)
        assertEquals(7, e.retryAfter)
    }

    @Test
    fun surfacesNameTheClient() = runTest {
        val http = Fake(200, """{"surfaces":[]}""")
        Api("http://srv", { "t" }, { null }, http, "mobile").surfaces()
        assertEquals("http://srv/api/v1/surfaces?client=mobile&blocks=2", http.sent.single().url)
    }
}
