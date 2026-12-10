package dev.protoflix.core.together

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class TogetherTest {
    private val film = TogetherMedia("itm_1", "itm_1", name = "Film")

    private class Player(var media0: TogetherMedia?, override val changesSpeed: Boolean = true) : TogetherPlayer {
        var pos = 0L
        var wish = false
        var wait = false
        var rate = 1f
        val seeks = mutableListOf<Long>()
        override val media get() = media0
        override fun positionMs() = pos
        override fun wantsPlay() = wish
        override fun waiting() = wait
        override fun play() { wish = true }
        override fun pause() { wish = false }
        override fun seekTo(ms: Long) { seeks += ms; pos = ms }
        override fun setSpeed(speed: Float) { rate = speed }
    }

    /** Records the actions; answers each with the room as it was. */
    private class Server(var reply: () -> String) : Http {
        val actions = mutableListOf<String>()
        override suspend fun open(request: HttpRequest): HttpResponse {
            if (request.url.contains("/actions")) actions += request.body!!.decodeToString()
            val bytes = reply().encodeToByteArray()
            return object : HttpResponse {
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

    private fun room(playing: Boolean, positionMs: Long, atMs: Long, version: Long = 1, by: String? = "Bob") = TogetherReply(
        TogetherRoom("r1", "ABC234", film, playing, positionMs, atMs, version, last_by = by,
            members = listOf(TogetherMember("a", "Alice", you = true), TogetherMember("b", "Bob"))),
        atMs,
    )

    private var now = 100_000L

    private fun TestScope.follower(p: Player, server: Server, notices: MutableList<TogetherNotice> = mutableListOf()): TogetherFollower {
        val api = Api("http://srv", { "t" }, { null }, server, "tv")
        val f = TogetherFollower(TogetherCalls(api, local = { now }), api, p, { notices += it }, { _, _ -> }, local = { now })
        f.scope = backgroundScope
        TogetherHold.hold(TogetherHold.Held("r1", "itm_1"))
        return f
    }

    @AfterTest
    fun out() = TogetherHold.hold(null)

    @Test
    fun sums() {
        val r = room(true, 60_000, 10_000).room
        assertEquals(65_000, TogetherSums.expectedMs(r, 15_000))
        assertEquals(60_000, TogetherSums.expectedMs(r, 9_500)) // a resume announced ahead
        assertEquals(false, TogetherSums.runsNow(r, 9_500))
        assertEquals(true to 1f, TogetherSums.correction(2_000))
        assertEquals(false to 0.95f, TogetherSums.correction(800))
        assertEquals(false to 1.05f, TogetherSums.correction(-800))
        assertEquals(false to 1f, TogetherSums.correction(200))
        assertEquals(false to 1.05f, TogetherSums.correction(-200, catching = true))
        val c = TogetherClock()
        c.sample(1000, 1400, 6000)
        c.sample(2000, 2040, 7030)
        c.sample(3000, 3900, 9000)
        assertEquals(5010, c.offsetMs)
    }

    @Test
    fun followsTheRoom() = runTest {
        val p = Player(film)
        val server = Server { "{}" }
        val f = follower(p, server)
        f.take(room(true, 60_000, now - 2_000))
        f.tick()
        assertTrue(p.wish, "plays as the room does")
        assertEquals(listOf(62_000L), p.seeks, "far: jumps to where the room is")
        // Near: a rate a little off, until the gap closes.
        now += 1_000; p.pos = 62_400
        f.tick()
        assertEquals(1.05f, p.rate)
        now += 250; p.pos = 63_200
        f.tick()
        assertEquals(1f, p.rate)
        assertTrue(server.actions.isEmpty(), "its own moves are not sent: ${server.actions}")
    }

    @Test
    fun sendsThePersonsMoves() = runTest {
        val p = Player(film)
        val notices = mutableListOf<TogetherNotice>()
        val server = Server { "{}" }
        val f = follower(p, server, notices)
        f.take(room(true, 60_000, now))
        p.pos = 60_000
        f.tick()
        // The player has its data for a while: from now on its moves are the person's.
        now += 2_000; p.pos = 62_000
        f.tick()
        // A pause on the remote.
        now += 1_000; p.pos = 63_000; p.wish = false
        f.tick(); runCurrent()
        assertTrue(server.actions.single().contains("\"pause\""), server.actions.toString())
        // A jump of the person's, 30 s ahead; the player waits for its data there (seen on the TV: the jump was lost).
        now += 1_000; p.pos = 93_000; p.wait = true
        f.tick(); runCurrent()
        assertTrue(server.actions.last().contains("\"seek\"") && server.actions.last().contains("93000"), server.actions.toString())
        // Bob pauses: said once.
        f.take(room(false, 70_000, now, version = 5))
        f.tick()
        assertEquals(listOf<TogetherNotice>(TogetherNotice.Paused("Bob")), notices)
    }

    @Test
    fun aStartingPlayerDoesNotMoveTheRoom() = runTest {
        // Seen on the TV, joining a paused room: the player starts in pause, then plays on its own once ready, on the
        // keyframe 5.5 s before the position asked. Neither is the person's: the room stays paused where it was.
        val p = Player(film)
        val server = Server { "{}" }
        val f = follower(p, server)
        f.take(room(false, 75_500, now - 10_000))
        p.wait = true; p.pos = 75_500
        f.tick()
        now += 500; p.wait = false; p.wish = true; p.pos = 70_000
        f.tick(); runCurrent()
        assertEquals(false, p.wish, "paused again, as the room is")
        assertEquals(listOf(75_500L), p.seeks, "back where the room is")
        repeat(10) { now += 250; f.tick(); runCurrent() }
        assertTrue(server.actions.isEmpty(), "nothing sent: ${server.actions}")
    }

    @Test
    fun withoutRatesItJumpsExactly() = runTest {
        // The tunnelled TV ignores speeds: 1.2 s ahead stayed 1.2 s ahead (2026-12-10). It jumps instead, past 0.5 s.
        val p = Player(film, changesSpeed = false)
        val f = follower(p, Server { "{}" })
        f.take(room(true, 60_000, now))
        p.wish = true; p.pos = 60_000
        f.tick()
        now += 4_000; p.pos = 64_300
        f.tick()
        assertEquals(emptyList<Long>(), p.seeks, "0.3 s: left alone")
        now += 1_000; p.pos = 66_200
        f.tick()
        assertEquals(listOf(65_000L), p.seeks)
        assertEquals(1f, p.rate, "never a rate")
    }

    @Test
    fun waitsForWhoLoads() = runTest {
        val p = Player(film)
        val notices = mutableListOf<TogetherNotice>()
        val f = follower(p, Server { "{}" }, notices)
        f.take(room(true, 60_000, now))
        f.tick()
        f.take(TogetherReply(room(false, 61_000, now, version = 2).room.copy(waiting_for = listOf("Bob")), now))
        f.tick()
        assertEquals(false, p.wish)
        assertEquals(listOf<TogetherNotice>(TogetherNotice.Waiting(listOf("Bob"))), notices)
        // Ready: the room resumes 800 ms later, the player with it.
        f.take(room(true, 61_000, now + 800, version = 3))
        f.tick()
        assertEquals(false, p.wish)
        now += 900
        f.tick()
        assertEquals(true, p.wish)
    }
}
