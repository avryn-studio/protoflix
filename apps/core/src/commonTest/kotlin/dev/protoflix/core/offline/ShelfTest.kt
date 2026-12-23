package dev.protoflix.core.offline

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ShelfTest {
    /** A server by route: each answer is (status, body), the latest wins. */
    private class Server : Http {
        val routes = mutableMapOf<String, Pair<Int, String>>()
        val sent = mutableListOf<HttpRequest>()
        var down = false

        override suspend fun open(request: HttpRequest): HttpResponse {
            if (down) throw dev.protoflix.core.api.Unreachable(RuntimeException("no network"))
            sent += request
            val key = request.method + " " + request.url.substringAfter("http://srv")
            val (status, body) = routes[key] ?: (404 to """{"code":"not_found"}""")
            val bytes = body.encodeToByteArray()
            return object : HttpResponse {
                var at = 0
                override val status = status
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

    private class Disk : Keeper {
        val fetches = mutableMapOf<Long, Fetch>()
        val asked = mutableListOf<Triple<String, String?, String>>()
        val deleted = mutableListOf<String>()
        override fun fetch(url: String, token: String?, name: String, title: String): Long {
            asked += Triple(url, token, name)
            val id = asked.size.toLong()
            fetches[id] = Fetch.Running(0, 0)
            return id
        }
        override fun status(fetch: Long) = fetches[fetch] ?: Fetch.Gone
        override fun cancel(fetch: Long) { fetches.remove(fetch) }
        override fun delete(path: String) { deleted += path }
        override fun playable(path: String) = "file://$path"
    }

    private val caps = Capabilities("android-mobile@1")
    private val title = KeptTitle("it_1", "Film", "movie", durationMs = 7_200_000)

    private fun copy(state: String, container: String = "mp4", progress: String = "null") =
        """{"id":"off_1","item_id":"it_1","mode":"converted","quality":"high","state":"$state","progress":$progress,"size_bytes":900,"container":"$container"}"""

    @Test
    fun theDownloadManagerNeverHoldsTheSession() = runTest {
        val server = Server()
        val disk = Disk()
        val shelf = Shelf({ null }, { }, disk) { 1_000 }
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        server.routes["POST /api/v1/me/offline"] = 200 to copy("ready")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready")
        server.routes["POST /api/v1/me/offline/off_1/ticket"] = 201 to """{"url":"/api/v1/files/offline/off_1/abc","expires_at":"2026-12-29T00:00:00Z"}"""
        shelf.keep(api, "tok", "acc", title, "high", caps)
        assertEquals(Triple("http://srv/api/v1/files/offline/off_1/abc", null, "off_1.mp4"), disk.asked.single())
    }

    @Test
    fun theCopiesFollowTheServerToItsNewAddress() = runTest {
        val server = Server()
        val disk = Disk()
        val shelf = Shelf({ null }, { }, disk) { 1_000 }
        server.routes["POST /api/v1/me/offline"] = 200 to copy("ready")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready")
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        assertEquals(Kept.FETCHING, shelf.keep(api, "tok", "acc", title, "high", caps).state)

        shelf.follow("http://srv", "http://new")
        assertTrue(shelf.of("http://srv", "acc").isEmpty())
        assertEquals(Kept.PREPARING, shelf.of("http://new", "acc").single().state)
        assertTrue(disk.fetches.isEmpty(), "the fetch from the old address goes on")
        shelf.dropOthers("http://new", "acc")
        assertEquals(1, shelf.of("http://new", "acc").size)
    }

    @Test
    fun aConversionIsFetchedOnceReadyThenKept() = runTest {
        val server = Server()
        val disk = Disk()
        var saved: String? = null
        val shelf = Shelf({ saved }, { saved = it }, disk) { 1_000 }
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        server.routes["POST /api/v1/me/offline"] = 200 to copy("preparing")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("preparing", progress = "0.4")
        val k = shelf.keep(api, "tok", "acc", title, "high", caps)
        assertEquals(Kept.PREPARING, k.state)
        assertEquals(0.4, k.serverProgress)
        assertTrue(disk.asked.isEmpty())

        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready")
        shelf.advance(api, "tok", "acc")
        assertEquals(Triple("http://srv/api/v1/me/offline/off_1/file", "tok", "off_1.mp4"), disk.asked.single())
        assertEquals(Kept.FETCHING, shelf.find("off_1")?.state)

        disk.fetches[1] = Fetch.Done("/files/off_1.mp4")
        shelf.advance(null, null, null) // no network: the fetch still ends
        val kept = shelf.find("off_1")!!
        assertEquals(Kept.KEPT, kept.state)
        assertEquals("file:///files/off_1.mp4", shelf.playable(kept))

        // Read again from what was saved, as at the next launch.
        val again = Shelf({ saved }, { saved = it }, disk) { 2_000 }
        assertEquals(listOf(kept), again.of("http://srv", "acc"))
        assertTrue(again.of("http://srv", "someone else").isEmpty())
    }

    @Test
    fun whatWasWatchedWithoutNetworkGoesBackWithIt() = runTest {
        val server = Server()
        var saved: String? = null
        val shelf = Shelf({ saved }, { saved = it }, Disk()) { 1_762_603_200_000 }
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        server.routes["POST /api/v1/me/offline"] = 200 to copy("ready", container = "matroska").replace("converted", "original")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready", container = "")
        shelf.keep(api, "tok", "acc", title, "original", caps)
        server.down = true
        shelf.watched("off_1", 60_000, 7_200_000, completed = false)
        runCatching { shelf.advance(api, "tok", "acc") }
        assertTrue(shelf.find("off_1")!!.unsent)

        server.down = false
        server.routes["POST /api/v1/me/offline/progress"] = 204 to ""
        server.sent.clear()
        shelf.advance(api, "tok", "acc")
        val body = server.sent.single { it.url.endsWith("/progress") }.body!!.decodeToString()
        assertTrue("\"position_ms\":60000" in body, body)
        assertTrue("\"at\":\"2025-11-08T12:00:00Z\"" in body, body)
        assertEquals(false, shelf.find("off_1")!!.unsent)
    }

    @Test
    fun aCopyRemovedOfflineIsForgottenByTheServerLater() = runTest {
        val server = Server()
        val disk = Disk()
        var saved: String? = null
        val shelf = Shelf({ saved }, { saved = it }, disk) { 1 }
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        server.routes["POST /api/v1/me/offline"] = 200 to copy("ready")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready")
        shelf.keep(api, "tok", "acc", title, "high", caps)
        disk.fetches[1] = Fetch.Done("/files/off_1.mp4")
        shelf.advance(null, null, null)

        server.down = true
        shelf.remove(api, "off_1")
        assertNull(shelf.find("off_1"))
        assertEquals(listOf("/files/off_1.mp4"), disk.deleted)

        server.down = false
        server.routes["DELETE /api/v1/me/offline/off_1"] = 204 to ""
        Shelf({ saved }, { saved = it }, disk) { 2 }.advance(api, "tok", "acc")
        assertTrue(server.sent.any { it.method == "DELETE" && it.url.endsWith("/off_1") })
    }

    @Test
    fun aFailedFetchStartsAgainTwiceThenFails() = runTest {
        val server = Server()
        val disk = Disk()
        var saved: String? = null
        val shelf = Shelf({ saved }, { saved = it }, disk) { 1 }
        val api = Api("http://srv", { "tok" }, { null }, server, "mobile")
        server.routes["POST /api/v1/me/offline"] = 200 to copy("ready")
        server.routes["GET /api/v1/me/offline/off_1"] = 200 to copy("ready")
        shelf.keep(api, "tok", "acc", title, "high", caps)
        disk.fetches[1] = Fetch.Running(10, 900, waiting = "wifi")
        shelf.advance(null, null, null)
        assertEquals("wifi", shelf.find("off_1")!!.waiting)
        repeat(2) { n ->
            disk.fetches[disk.asked.size.toLong()] = Fetch.Failed
            shelf.advance(api, "tok", "acc") // failed, back to the server, fetched again
            assertEquals(Kept.FETCHING, shelf.find("off_1")!!.state)
            assertEquals(n + 2, disk.asked.size)
        }
        disk.fetches[disk.asked.size.toLong()] = Fetch.Failed
        shelf.advance(api, "tok", "acc")
        assertEquals(Kept.FAILED, shelf.find("off_1")!!.state)
    }

    @Test
    fun copiesOfOtherAccountsAreRemovedOnlyWhenAsked() = runTest {
        val disk = Disk()
        fun kept(id: String, server: String, account: String) =
            """{"copyId":"$id","itemId":"it","server":"$server","account":"$account","title":"T","kind":"movie","state":"kept","path":"/m/$id"}"""
        var saved: String? = """{"items":[${kept("a", "http://srv", "me")},${kept("b", "http://srv", "gone")},${kept("c", "http://old", "me")}],""" +
            """"forget":[{"server":"http://srv","account":"gone","copyId":"x"},{"server":"http://srv","account":"me","copyId":"y"}]}"""
        val shelf = Shelf({ saved }, { saved = it }, disk) { 1_000 }
        assertEquals(listOf("b", "c"), shelf.others("http://srv", "me").map { it.copyId })

        shelf.dropOthers("http://srv", "me")
        assertEquals(listOf("a"), shelf.items.value.map { it.copyId })
        assertEquals(listOf("/m/b", "/m/c"), disk.deleted)
        // What this account still has to tell its server stays; the others' cannot be told.
        assertTrue(saved!!.contains("\"y\"") && !saved!!.contains("\"x\""))
    }
}
