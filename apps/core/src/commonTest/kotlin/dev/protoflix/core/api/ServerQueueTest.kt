package dev.protoflix.core.api

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class ServerQueueTest {
    /** A server that answers by route, can drop the network, and keeps what it was sent. */
    private class Server : Http {
        val sent = mutableListOf<Pair<String, String>>()
        val ifMatch = mutableListOf<String?>()
        var down = false
        /** Edits refused: the queue changed meanwhile. */
        var conflict = false
        var fresh = QUEUE
        var advance = QUEUE_AFTER

        override suspend fun open(request: HttpRequest): HttpResponse {
            val path = request.url.substringAfter("http://srv").substringBefore('?')
            if (down && path.endsWith("/advance")) throw Unreachable(Exception("offline"))
            sent += path to request.body?.decodeToString().orEmpty()
            ifMatch += request.headers["If-Match"]
            val edit = path.startsWith("/api/v1/music/queue/items/") || path == "/api/v1/music/queue/order" || path == "/api/v1/music/queue/upcoming"
            val body = when {
                edit && conflict -> """{"code":"queue_conflict","status":409}"""
                edit -> fresh
                path == "/api/v1/music/queue" -> if (conflict) fresh else QUEUE
                path == "/api/v1/music/queue/advance" -> advance
                else -> ""
            }
            return object : HttpResponse {
                val bytes = body.encodeToByteArray()
                var done = false
                override val status = if (body.isEmpty()) 204 else if ("queue_conflict" in body) 409 else 200
                override fun header(name: String): String? = null
                override suspend fun read(buffer: ByteArray): Int {
                    if (done || bytes.isEmpty()) return -1
                    done = true
                    bytes.copyInto(buffer)
                    return bytes.size
                }
                override fun close() {}
            }
        }
    }

    private companion object {
        fun item(id: String, extra: String = "") = """{"id":"$id","source":"library","track_id":"trk_$id","title":"$id"$extra}"""
        val QUEUE = """{"device_id":"dev_1","version":1,"current":${item("a")},"upcoming":[${item("b", ",\"unavailable\":\"gone\"")},${item("c")},${item("d")}]}"""
        /** The server's answer: another song than the one the phone moved to (a change from elsewhere). */
        val QUEUE_AFTER = """{"version":2,"previous":${item("a")},"current":${item("x")},"upcoming":[${item("y")}]}"""
    }

    /** A song that cannot be heard is passed over at once; what was played is told, with the song that follows. */
    @Test
    fun theNextSongPlaysAtOnceAndIsTold() = runTest {
        val server = Server()
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "2026-12-10T03:00:00Z" }
        assertEquals("a", q.start("album", "alb_1")?.id)
        val next = q.step("ended", 180_000)
        assertEquals("c", next?.id)
        assertEquals("c", q.playing)
        runCurrent()
        val report = server.sent.last { it.first.endsWith("/advance") }.second
        assertTrue("\"item_id\":\"a\"" in report && "\"reason\":\"ended\"" in report && "\"next_item_id\":\"c\"" in report, report)
    }

    /** A song chosen further down the queue plays at once; what was played is told as a jump, not as a song disliked. */
    @Test
    fun aSongChosenInTheQueuePlaysAtOnce() = runTest {
        val server = Server()
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "tv"), this) { "now" }
        q.start("album", "alb_1")
        assertNull(q.jump("b", 5_000), "a song gone cannot be chosen")
        assertNull(q.jump("zz", 5_000))
        assertEquals("d", q.jump("d", 5_000)?.id)
        assertEquals("d", q.playing)
        assertEquals("a", q.queue.value?.previous?.id)
        assertTrue(q.queue.value!!.upcoming.isEmpty())
        runCurrent()
        val report = server.sent.last { it.first.endsWith("/advance") }.second
        assertTrue("\"reason\":\"jump\"" in report && "\"next_item_id\":\"d\"" in report, report)
    }

    /** The server's answer prevails: a song other than the one playing is played. */
    @Test
    fun theServersAnswerPrevails() = runTest {
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, Server(), "mobile"), this) { "now" }
        val told = mutableListOf<String>()
        q.onPlay = { told += it.id }
        q.start("album", "alb_1")
        q.step("skipped", 1_000)
        runCurrent()
        assertEquals(listOf("x"), told)
        assertEquals("x", q.queue.value?.current?.id)
    }

    /** Without network the reports wait, then go out together, in order. */
    @Test
    fun reportsWaitForTheNetworkInOrder() = runTest {
        val server = Server()
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "now" }
        q.start("album", "alb_1")
        server.down = true
        q.step("ended", 1)
        runCurrent()
        server.down = false
        q.step("skipped", 2)
        runCurrent()
        val batches = server.sent.filter { it.first.endsWith("/advance") }
        assertEquals(1, batches.size)
        val body = batches.single().second
        assertTrue(body.indexOf("\"item_id\":\"a\"") in 0 until body.indexOf("\"item_id\":\"c\""), body)
    }

    /** « Précédent » goes back to the song before and says so; nothing before, nothing happens. */
    @Test
    fun previousGoesBack() = runTest {
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, Server(), "mobile"), this) { "now" }
        q.start("album", "alb_1")
        assertNull(q.previous(500))
        q.step("ended", 1)
        assertEquals("a", q.previous(800)?.id)
        assertEquals("c", q.queue.value?.upcoming?.first()?.id)
    }

    /** A new queue (another device's « Écouter sur… ») starts its ids again: the same id with another song is played. */
    @Test
    fun aNewQueueWithTheSameIdsIsFollowed() = runTest {
        val server = Server()
        server.advance = """{"version":1,"current":{"id":"c","source":"library","track_id":"trk_other","title":"other"},"upcoming":[]}"""
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "now" }
        val told = mutableListOf<String?>()
        q.onPlay = { told += it.track_id }
        q.start("album", "alb_1")
        q.step("ended", 1)
        runCurrent()
        assertEquals(listOf<String?>("trk_other"), told)
    }

    /** Only this device's events count; « moved_away » stops, a newer version is read again. */
    @Test
    fun eventsOfThisDeviceOnly() = runTest {
        val server = Server()
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "now" }
        q.start("album", "alb_1")
        fun ev(device: String, version: Int, reason: String) =
            ServerEvent("1", "music.queue.changed", """{"device_id":"$device","version":$version,"reason":"$reason"}""")
        assertEquals(QueueChange.None, q.heard(ev("dev_other", 9, "moved_away")))
        assertEquals(QueueChange.MovedAway, q.heard(ev("dev_1", 2, "moved_away")))
        assertEquals(QueueChange.Newer, q.heard(ev("dev_1", 2, "edited")))
        assertEquals(QueueChange.None, q.heard(ev("dev_1", 1, "edited")))
        assertEquals(QueueChange.Transferred, q.heard(ev("dev_1", 3, "transferred")))
        assertTrue(ServerQueue.transferHere(ev("dev_1", 3, "transferred")))
        assertTrue(!ServerQueue.transferHere(ev("dev_1", 3, "edited")))
    }

    /** An edit is shown at once and sent on its version; the server's queue then prevails. */
    @Test
    fun editsAreShownThenSentOnTheirVersion() = runTest {
        val server = Server()
        server.fresh = """{"device_id":"dev_1","version":2,"current":${item("a")},"upcoming":[${item("d")},${item("c")}]}"""
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "now" }
        q.start("album", "alb_1")
        q.move("d", -1)
        assertEquals(listOf("b", "d", "c"), q.queue.value?.upcoming?.map { it.id })
        runCurrent()
        assertEquals("/api/v1/music/queue/order", server.sent.last().first)
        assertTrue("\"item_ids\":[\"b\",\"d\",\"c\"]" in server.sent.last().second, server.sent.last().second)
        assertEquals("\"q1\"", server.ifMatch.last())
        assertEquals(2L, q.queue.value?.version)
        q.remove("d")
        assertEquals(listOf("c"), q.queue.value?.upcoming?.map { it.id })
        runCurrent()
        assertEquals("\"q2\"", server.ifMatch.last())
    }

    /** A queue changed meanwhile refuses the edit: it is read again and shown as it now is. */
    @Test
    fun aConflictReadsTheQueueAgain() = runTest {
        val server = Server()
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, server, "mobile"), this) { "now" }
        q.start("album", "alb_1")
        server.conflict = true
        server.fresh = """{"device_id":"dev_1","version":5,"current":${item("a")},"upcoming":[${item("z")}]}"""
        q.clear()
        assertEquals(emptyList(), q.queue.value?.upcoming)
        runCurrent()
        assertEquals(listOf("z"), q.queue.value?.upcoming?.map { it.id })
        assertEquals(5L, q.queue.value?.version)
    }

    /** A queue sent here is played from its song; one that ended, or whose song cannot be heard, is not. */
    @Test
    fun aQueueSentHereIsResumed() = runTest {
        val q = ServerQueue(Api("http://srv", { "t" }, { null }, Server(), "mobile"), this) { "now" }
        val sent = PlayQueue(device_id = "dev_1", version = 4, position_ms = 61_000, current = PlayQueueItem(id = "b", source = "library", track_id = "trk_b"))
        assertEquals("b", q.resume(sent)?.id)
        assertTrue(q.isPlaying(sent.current))
        assertEquals(4L, q.queue.value?.version)
        assertNull(q.resume(sent.copy(ended = true)))
        assertNull(q.resume(sent.copy(current = sent.current!!.copy(unavailable = "gone"))))
    }
}
