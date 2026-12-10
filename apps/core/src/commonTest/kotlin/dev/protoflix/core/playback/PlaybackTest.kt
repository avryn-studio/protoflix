package dev.protoflix.core.playback

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.AudioCap
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.VideoCap
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class PlaybackTest {
    @BeforeTest
    fun forgetTheLink() = LinkMemory.forget()

    /** A server that answers by route, and remembers what it was asked. */
    private class Server(val session: String, val detail: String = FILM) : Http {
        val asked = mutableListOf<Pair<String, String>>()
        val bodies = mutableListOf<String>()

        override suspend fun open(request: HttpRequest): HttpResponse {
            val path = request.url.substringAfter("http://srv").substringBefore('?')
            asked += request.method to path
            request.body?.let { bodies += it.decodeToString() }
            val body = when {
                request.method == "GET" && path == "/api/v1/items/itm_1" -> detail
                path == "/api/v1/me/preferences" -> "{}"
                request.method == "POST" && path == "/api/v1/playback/sessions" -> session
                request.method == "PATCH" -> session.replace("\"timeline_offset_ms\":0", "\"timeline_offset_ms\":3600000")
                else -> ""
            }
            return object : HttpResponse {
                val bytes = body.encodeToByteArray()
                var done = false
                override val status = if (body.isEmpty() && request.method == "GET") 404 else 200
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

    private class Player(val throughput: Long? = null) : MediaPlayer {
        val loads = mutableListOf<Pair<String, Long>>()
        val holds = mutableListOf<Long>()
        override fun holdStart(bufferMs: Long, maxMs: Long) { holds += bufferMs }
        val seeks = mutableListOf<Long>()
        override var listener: MediaPlayer.Listener? = null
        override fun load(url: String, hls: Boolean, growing: Boolean, startMs: Long) { loads += url to startMs }
        override fun retry() {}
        override var playWhenReady = false
        override val isPlaying get() = playWhenReady
        override val state = MediaPlayer.State.Ready
        override fun seekTo(ms: Long) { seeks += ms }
        override var positionMs = 0L
        override var knownDurationMs: Long? = 0L
        override val bufferedMs = 0L
        override fun selectAudio(index: Int, language: String?) {}
        override fun takeThroughput(): Long? = throughput
        override fun setToken(token: String?) {}
        override fun release() {}
    }

    private companion object {
        const val FILM = """{"id":"itm_1","kind":"movie","title":"Film","duration_ms":7200000,"progress":{"position_ms":600000},
                       "editions":[{"id":"ed","versions":[{"id":"ver","audio":[{"id":"a1","kind":"audio","language":"fre"}]}]}]}"""
        /** A 10-bit H.264 film with TrueHD sound, played as it is. */
        const val TEN_BIT = """{"id":"itm_1","kind":"movie","title":"Film","duration_ms":7200000,
                       "editions":[{"id":"ed","versions":[{"id":"ver",
                       "video":[{"id":"v1","kind":"video","codec":"h264","bit_depth":10,"width":1920,"height":1080}],
                       "audio":[{"id":"a1","kind":"audio","codec":"truehd","language":"fre"}]}]}]}"""
        const val DIRECT = """{"id":"ps_1","mode":"direct_play","output_complete":true,"timeline_offset_ms":0,"duration_ms":7200000,
                       "delivery":{"protocol":"http_range","url":"/api/v1/media/s/tok/file"}}"""
    }

    /** What a phone declares: H.264 8 and 10 bits, HEVC, TrueHD and AAC, less what this visit saw fail. */
    private fun declared(without: Set<String>) = Capabilities(
        profile = "android-mobile@1",
        video = listOf(VideoCap("h264", 4096, 2304, listOf(8, 10)), VideoCap("hevc", 3840, 2160, listOf(8, 10))).filter { it.codec !in without },
        audio = listOf(AudioCap("truehd", 8), AudioCap("aac", 8)).filter { it.codec !in without },
    )

    private fun TestScope.directPlayback(server: Server, player: Player, probe: (suspend () -> Long?)? = null) =
        Playback(Api("http://srv", { "t" }, { null }, server, "mobile"), player, ::declared, backgroundScope, { testScheduler.currentTime }, measureLink = probe)

    /** The server converts into H.264: a failing H.264 stream loses its 10 bits, never the codec (which left nothing to convert to). */
    @Test
    fun aFailingTenBitH264KeepsH264AndDropsItsTenBits() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player()
        val p = directPlayback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.listener!!.onFailure(MediaPlayer.Failure.Decoder(audio = false))
        runCurrent()
        val again = server.bodies.filter { "capabilities" in it }
        assertEquals(2, again.size, "a second session is asked")
        val last = again.last()
        assertTrue("\"codec\":\"h264\"" in last, last)
        assertTrue("\"bit_depths\":[8]" in last, last)
        assertTrue("\"codec\":\"truehd\"" in last, "the sound is not blamed: $last")
    }

    /**
     * A file sent as it is that "ends" at once was not read (an AVI of Lost on the TV, 2026-12-08): the server is asked
     * to convert it, and the player does not end, so no next episode comes in its place. At its real end, it ends.
     */
    @Test
    fun aFileThatEndsAtOnceIsConvertedInsteadOfEnding() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player()
        val p = directPlayback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.positionMs = 142
        player.listener!!.onState(MediaPlayer.State.Ended)
        runCurrent()
        assertTrue(p.phase.value !is Playback.Phase.Ended, "not an end: ${p.phase.value}")
        assertEquals(2, server.bodies.count { "capabilities" in it }, "a second session is asked")
        player.positionMs = 7_200_000
        player.listener!!.onState(MediaPlayer.State.Ended)
        runCurrent()
        assertTrue(p.phase.value is Playback.Phase.Ended, "the real end: ${p.phase.value}")
    }

    /** The sound's decoder failing takes the sound's codec off, and leaves the picture alone. */
    @Test
    fun aFailingSoundDecoderBlamesTheSound() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player()
        val p = directPlayback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.listener!!.onFailure(MediaPlayer.Failure.Decoder(audio = true))
        runCurrent()
        val last = server.bodies.last { "capabilities" in it }
        assertTrue("\"codec\":\"truehd\"" !in last, last)
        assertTrue("\"bit_depths\":[8,10]" in last, last)
    }

    /** In the background nothing reopens: a refused request does not bring the film back. */
    @Test
    fun inTheBackgroundAFailureOpensNothing() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        p.suspendPlayback()
        runCurrent()
        val before = server.asked.count { it.first == "POST" && it.second == "/api/v1/playback/sessions" }
        player.listener!!.onFailure(MediaPlayer.Failure.Network)
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(before, server.asked.count { it.first == "POST" && it.second == "/api/v1/playback/sessions" })
        assertTrue(!player.playWhenReady)
    }

    /**
     * Renewed from outside above the remote quality cap, the session is ended by the server (409 session_ended, audit
     * V1, 11.1): a new one is asked at the place reached, and no error is shown.
     */
    @Test
    fun aSessionEndedAtRenewalReopensWhereItStood() = runTest {
        val renewing = DIRECT.replace("\"output_complete\":true", "\"output_complete\":true,\"renew_after_ms\":60000")
        val server = Server(renewing)
        val ended = object : Http {
            override suspend fun open(request: HttpRequest): HttpResponse {
                if (request.method != "GET" || !request.url.endsWith("/api/v1/playback/sessions/ps_1")) return server.open(request)
                server.asked += "GET" to "/api/v1/playback/sessions/ps_1"
                val bytes = """{"code":"session_ended","status":409}""".encodeToByteArray()
                return object : HttpResponse {
                    var done = false
                    override val status = 409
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
        val player = Player()
        val p = Playback(Api("http://srv", { "t" }, { null }, ended, "mobile"), player, ::declared, backgroundScope, { testScheduler.currentTime })
        p.start("itm_1", null, fromStart = true)
        // The link is measured first (no probe here): the session comes once that is given up.
        while (p.session.value == null && testScheduler.currentTime < 30_000) advanceTimeBy(500)
        assertEquals(60000L, p.session.value?.renew_after_ms, "renewal planned")
        player.positionMs = 1_234_000
        advanceTimeBy(61_000)
        runCurrent()
        assertTrue(server.asked.contains("GET" to "/api/v1/playback/sessions/ps_1"), "the session is renewed")
        val opened = server.bodies.filter { "start_position_ms" in it }
        assertEquals(2, opened.size, "a second session is asked: $opened")
        assertTrue("\"start_position_ms\":1234000" in opened.last(), opened.last())
        assertTrue(p.phase.value !is Playback.Phase.Failed, "no error: ${p.phase.value}")
    }

    private val hls = """{"id":"ps_1","mode":"transcode","output_complete":false,"timeline_offset_ms":0,"duration_ms":7200000,
        "delivery":{"protocol":"hls-fmp4","url":"/api/v1/media/s/tok/hls/main.m3u8"}}"""

    private fun TestScope.playback(server: Server, player: Player, probe: (suspend () -> Long?)? = null) =
        Playback(Api("http://srv", { "t" }, { null }, server, "mobile"), player, { Capabilities(profile = "android-mobile@1") }, backgroundScope, { testScheduler.currentTime }, measureLink = probe)

    @Test
    fun opensWhereTheViewerStoppedUnderTheAppsProfile() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = false)
        runCurrent()
        assertEquals(Playback.Phase.Playing, p.phase.value)
        assertEquals("http://srv/api/v1/media/s/tok/hls/main.m3u8" to 600_000L, player.loads.single())
        val request = server.bodies.single { "capabilities" in it }
        assertTrue("\"start_position_ms\":600000" in request, request)
        assertTrue("\"profile\":\"android-mobile@1\"" in request, request)
        assertTrue("\"audio_track_id\":\"a1\"" in request, request)
    }

    @Test
    fun aJumpBeyondTheConvertedPartAsksTheServerOnceTheFingerRests() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.knownDurationMs = 120_000 // two minutes converted so far
        p.seekTo(60_000)
        assertEquals(listOf(60_000L), player.seeks) // inside: the player's own jump
        p.seekTo(3_600_000)
        p.seekTo(3_700_000) // the finger moves on: only the last one counts
        advanceTimeBy(100)
        assertTrue(server.asked.none { it.first == "PATCH" })
        advanceTimeBy(400)
        runCurrent()
        assertEquals(1, server.asked.count { it.first == "PATCH" })
        // The new playlist starts at the session's new offset: the player starts at the remaining part.
        assertEquals(100_000L, player.loads.last().second)
    }

    @Test
    fun leavingClosesTheSessionWithItsLastPosition() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.positionMs = 42_000
        p.release()
        testScheduler.advanceUntilIdle()
        // Closing runs on its own dispatcher, beyond the screen's life: wait for it, in real time, two seconds at most.
        withContext(Dispatchers.Default) { repeat(100) { if (server.asked.none { it.first == "DELETE" }) delay(20) } }
        assertTrue(server.asked.any { it.first == "DELETE" && it.second == "/api/v1/playback/sessions/ps_1" }, server.asked.toString())
        assertTrue(server.bodies.any { "\"position_ms\":42000" in it && "\"state\":\"paused\"" in it }, server.bodies.toString())
    }

    /**
     * A stream above three quarters of the measured link starts on 4 s of buffer (the web's adaptive.ts): 2.66 Mb/s
     * for 2.49 measured, as seen at 3 Mb/s. The first start, with nothing measured yet, holds nothing.
     */
    @Test
    fun aStreamThatFillsTheLinkHoldsItsStart() = runTest {
        val tight = DIRECT.replace("\"duration_ms\":7200000,", "\"duration_ms\":7200000,\"output\":{\"bitrate_bps\":2660000},")
        val server = Server(tight)
        val player = Player(throughput = 2_490_000)
        val p = directPlayback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        assertEquals(listOf(0L), player.holds)
        player.listener!!.onPlayingChanged(true)
        runCurrent()
        player.listener!!.onFailure(MediaPlayer.Failure.Network)
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(4_000L, player.holds.last(), player.holds.toString())
    }

    /** The first session in « auto » declares the link measured before it, measured once. */
    @Test
    fun theFirstSessionDeclaresTheMeasuredLink() = runTest {
        val server = Server(hls)
        var probes = 0
        val p = playback(server, Player(), probe = { probes++; 3_000_000L })
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        val first = server.bodies.first { "capabilities" in it }
        assertTrue("\"max_bitrate_bps\":3000000" in first, first)
        assertEquals(1, probes)
    }
}
