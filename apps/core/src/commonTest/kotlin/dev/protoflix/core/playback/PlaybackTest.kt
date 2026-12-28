package dev.protoflix.core.playback

import kotlin.concurrent.Volatile
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.AudioCap
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.VideoCap
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import dev.protoflix.core.api.Track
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
        @Volatile var asked: List<Pair<String, String>> = emptyList()
        /** Replaced whole on each request: progress is sent from another thread while a test reads. */
        @Volatile var bodies: List<String> = emptyList()
        /** How long a new session takes to come, as a server converting (virtual time). */
        var sessionDelayMs = 0L
        /** How long a jump beyond the converted part takes, the same. */
        var seekDelayMs = 0L
        /** The session given from the second ask on (a server that learnt); the first one otherwise. */
        var later: String? = null
        /** What the next report of position is answered, once: the server advises once a session. */
        @Volatile var reply = ""
        private var posts = 0

        override suspend fun open(request: HttpRequest): HttpResponse {
            val path = request.url.substringAfter("http://srv").substringBefore('?')
            if (request.method == "POST" && path == "/api/v1/playback/sessions" && sessionDelayMs > 0) delay(sessionDelayMs)
            if (request.method == "PATCH" && seekDelayMs > 0) delay(seekDelayMs)
            asked += request.method to path
            request.body?.let { bodies = bodies + it.decodeToString() }
            val body = when {
                request.method == "GET" && path == "/api/v1/items/itm_1" -> detail
                path == "/api/v1/me/preferences" -> "{}"
                request.method == "POST" && path == "/api/v1/playback/sessions" -> if (posts++ > 0) later ?: session else session
                request.method == "PATCH" -> session.replace("\"timeline_offset_ms\":0", "\"timeline_offset_ms\":3600000")
                path.endsWith("/progress") -> reply.also { reply = "" }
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
        override fun load(url: String, hls: Boolean, growing: Boolean, startMs: Long) {
            loads += url to startMs
            onLoad?.invoke()
        }
        /** What happens inside a load, before the new film is there. */
        var onLoad: (() -> Unit)? = null
        override fun retry() {}
        override var videoDecoder: String? = null
        override var playWhenReady = false
        /** Set: the player holds (on its last picture, say) whatever it was asked. */
        var playing: Boolean? = null
        override val isPlaying get() = playing ?: playWhenReady
        override val state = MediaPlayer.State.Ready
        override fun seekTo(ms: Long) { seeks += ms }
        override var positionMs = 0L
        override var knownDurationMs: Long? = 0L
        override var bufferedMs = 0L
        /** What [retryAudioHere] answers: a step tried here, or null for the server. */
        var retryStep: String? = null
        override fun retryAudioHere(): String? = retryStep
        override fun selectAudio(index: Int, count: Int, language: String?) {}
        override fun takeThroughput(): Long? = throughput
        override fun setToken(token: String?) {}
        val texts = mutableListOf<Pair<String?, String?>>()
        override fun showText(url: String?, language: String?) { texts += url to language }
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

    private fun TestScope.directPlayback(server: Server, player: Player, probe: (suspend () -> Long?)? = null, options: Playback.Options = Playback.Options()) =
        Playback(Api("http://srv", { "t" }, { null }, server, "mobile"), player, ::declared, backgroundScope, { testScheduler.currentTime }, measureLink = probe, options = options)

    private fun Server.sessionsAsked() = bodies.count { "capabilities" in it }

    /** « Jamais de pause » already lowered the picture when the session is given: the player says it, with its height. */
    @Test
    fun aLoweredSessionIsSaidWithItsHeight() = runTest {
        val lowered = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"transcode\",\"lowered\":{\"width\":960,\"height\":540}")
        val p = directPlayback(Server(lowered), Player())
        assertEquals(null, p.lowered.value)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        assertEquals(Lowered("ps_1", 540), p.lowered.value)
    }

    /** A player that shows the subtitles itself (a Cast receiver) is given the chosen track's address, then none. */
    @Test
    fun theChosenSubtitlesGoToThePlayer() = runTest {
        val withText = DIRECT.replace("\"url\":\"/api/v1/media/s/tok/file\"}",
            "\"url\":\"/api/v1/media/s/tok/file\",\"subtitles\":[{\"track_id\":\"s1\",\"url\":\"/api/v1/media/s/tok/subtitles/s1.vtt\",\"language\":\"fre\"}]}")
        assertTrue("s1.vtt" in withText)
        val player = Player()
        val p = directPlayback(Server(withText), player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        p.chooseSubtitle(dev.protoflix.core.api.Track("s1", "subtitle", language = "fre"))
        runCurrent()
        assertEquals("http://srv/api/v1/media/s/tok/subtitles/s1.vtt" to "fre", player.texts.last())
        p.chooseSubtitle(null)
        runCurrent()
        assertEquals(null to null, player.texts.last())
    }

    /** The heartbeat's reply carries the size « Jamais de pause » lowered to; an older server leaves it out. */
    @Test
    fun aHeartbeatReplyReadsLowered() {
        val wire = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }
        val r = wire.decodeFromString(dev.protoflix.core.api.ProgressReply.serializer(), """{"lowered":{"width":1280,"height":534}}""")
        assertEquals(534, r.lowered?.height)
        assertEquals(null, wire.decodeFromString(dev.protoflix.core.api.ProgressReply.serializer(), "{}").lowered)
    }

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
     * The next episode put up with the app already away (Home pressed during the countdown, seen on the TV on
     * 2026-12-15): it waits in silence, its session freed, and plays on the way back.
     */
    @Test
    fun aFilmOpenedInTheBackgroundWaitsForTheWayBack() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.suspendPlayback()
        p.start("itm_1", null, fromStart = true)
        advanceTimeBy(10_000)
        runCurrent()
        assertTrue(!player.playWhenReady, "playing in the background")
        // Closed on its own thread, in real time.
        withContext(Dispatchers.Default) { repeat(100) { if (server.asked.none { it.first == "DELETE" }) delay(20) } }
        assertTrue(server.asked.any { it.first == "DELETE" }, "its session is kept: ${server.asked}")
        p.resumePlayback()
        runCurrent()
        assertTrue(player.playWhenReady, "still silent on the way back")
        assertTrue(p.phase.value is Playback.Phase.Playing, "${p.phase.value}")
    }

    /** Another language or quality on a paused film: the new session waits, paused, and one playing goes on. */
    @Test
    fun aPausedFilmStaysPausedInItsNewSession() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        assertTrue(player.playWhenReady, "a film that starts plays")
        p.pause()
        p.chooseAudio(Track(id = "a2", kind = "audio", language = "eng"))
        runCurrent()
        assertEquals(2, player.loads.size)
        assertTrue(!player.playWhenReady, "a language chosen during the pause starts the film")
        p.play()
        p.chooseQuality("720p")
        runCurrent()
        assertEquals(3, player.loads.size)
        assertTrue(player.playWhenReady, "a quality chosen while playing stops the film")
        p.pause()
        p.retry()
        runCurrent()
        assertTrue(player.playWhenReady, "« Retry » leaves the film stopped")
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
        // No probe: it reads on Dispatchers.IO in real time, which the virtual clock below would race.
        val p = Playback(Api("http://srv", { "t" }, { null }, ended, "mobile"), player, ::declared, backgroundScope, { testScheduler.currentTime }, measureLink = null)
        p.start("itm_1", null, fromStart = true)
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

    /** The server slow to restart elsewhere: the stream before fails meanwhile, the film still goes where it was asked. */
    @Test
    fun aStreamLostDuringAJumpDoesNotBringTheFilmBack() = runTest {
        val server = Server(hls).apply { seekDelayMs = 16_000 }
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.knownDurationMs = 120_000
        player.positionMs = 60_000
        p.seekTo(3_600_000)
        advanceTimeBy(5_000) // asked, not answered yet
        player.listener?.onFailure(MediaPlayer.Failure.Network)
        advanceTimeBy(60_000)
        runCurrent()
        val opened = server.bodies.filter { "start_position_ms" in it }.drop(1)
        assertTrue(opened.all { "\"start_position_ms\":3600000" in it }, "never back to the place before: $opened")
        assertTrue(p.phase.value !is Playback.Phase.Failed, "no error: ${p.phase.value}")
        assertEquals(null, player.loads.drop(1).firstOrNull { it.second == 60_000L })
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

    /**
     * The server lifts the limit: the session it asks for has none. The probe's low answer, still kept, came back
     * instead: a TV went from 1.6 to 2, 4 Mb/s and back to 1.6, reloading every minute for ten minutes (2026-12-21).
     */
    @Test
    fun aLiftedLimitIsNotTheProbeAgain() = runTest {
        val server = Server(hls)
        val player = Player(throughput = 200_000_000L)
        val p = playback(server, player, probe = { 1_638_400L })
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        fun asks() = server.bodies.filter { "capabilities" in it }
        suspend fun advised(limit: Long, sessions: Int) {
            server.reply = "{\"adapt\":{\"max_bitrate_bps\":$limit,\"direction\":\"up\",\"reason\":\"throughput_high\"}}"
            player.listener!!.onPlayingChanged(true)
            // Reports leave on their own dispatcher: real time, five seconds at most.
            repeat(250) {
                if (asks().size < sessions) {
                    withContext(Dispatchers.Default) { delay(20) }
                    runCurrent()
                }
            }
            assertEquals(sessions, asks().size)
        }
        assertTrue("\"max_bitrate_bps\":1638400" in asks().single())
        advised(4_000_000, 2)
        assertTrue("\"max_bitrate_bps\":4000000" in asks().last(), asks().last())
        advised(0, 3)
        assertTrue("\"max_bitrate_bps\":0" in asks().last(), asks().last())
    }

    /** The player stops the former film inside the new one's load: what is told then is where the new one begins. */
    @Test
    fun aChangeOfSessionTellsNoOldPlace() = runTest {
        val server = Server(hls)
        val player = Player()
        val p = playback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.positionMs = 69_000
        server.later = hls.replace("\"timeline_offset_ms\":0", "\"timeline_offset_ms\":1114000")
        val told = mutableListOf<Long>()
        player.onLoad = { told += p.filmPosition() }
        p.chooseQuality("original")
        runCurrent()
        assertEquals(listOf(69_000L), told)
        player.positionMs = 0
        assertEquals(1_114_000L, p.filmPosition())
    }

    /** A film picked up again offers to start over; the offer goes with a jump, and a place given by another device makes none. */
    @Test
    fun aResumeOffersToStartOver() = runTest {
        val player = Player()
        val p = directPlayback(Server(DIRECT), player)
        p.start("itm_1", null, fromStart = false)
        runCurrent()
        assertEquals(600_000L, p.resumedFrom.value)
        assertEquals(600_000L, player.loads.last().second)
        p.startOver()
        assertEquals(null, p.resumedFrom.value)
        assertEquals(0L, player.seeks.last())

        val other = Player()
        val q = directPlayback(Server(DIRECT), other)
        q.start("itm_1", null, fromStart = false, atMs = 5_000)
        runCurrent()
        assertEquals(null, q.resumedFrom.value)
        assertEquals(5_000L, other.loads.last().second)
    }

    /** The sound is tried again here first, told to the server; only when nothing is left here does the server convert it. */
    @Test
    fun theSoundIsTriedHereBeforeTheServer() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player()
        val p = directPlayback(server, player)
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        player.retryStep = "stereo"
        player.listener!!.onFailure(MediaPlayer.Failure.Decoder(audio = true, detail = "AUDIO_TRACK_INIT_FAILED"))
        runCurrent()
        assertEquals(1, server.sessionsAsked(), "no new session while it is tried here")
        withContext(Dispatchers.Default) { delay(200) }
        assertTrue(server.bodies.any { "tried again here: stereo" in it }, server.bodies.toString())
        player.retryStep = null
        player.listener!!.onFailure(MediaPlayer.Failure.Decoder(audio = true))
        runCurrent()
        assertEquals(2, server.sessionsAsked())
        assertTrue("\"codec\":\"truehd\"" !in server.bodies.last { "capabilities" in it })
    }

    /** A remux copies the picture: the TV avoids a failing decoder there too; the phone, as before, only in direct play. */
    @Test
    fun aRemuxAvoidsAFailingDecoderWhenAsked() = runTest {
        val remux = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"remux\"")
        for (tv in listOf(false, true)) {
            val server = Server(remux, TEN_BIT)
            val player = Player()
            val p = directPlayback(server, player, options = Playback.Options(retryInRemux = tv))
            p.start("itm_1", null, fromStart = true)
            runCurrent()
            player.listener!!.onFailure(MediaPlayer.Failure.Decoder(audio = false))
            runCurrent()
            assertEquals(if (tv) 2 else 1, server.sessionsAsked(), "retryInRemux=$tv")
        }
    }

    /** 3 s of film in hand and no picture 4 s on: the picture is asked of the server, said as no_picture with its decoder. */
    @Test
    fun noPictureAsksTheServer() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player().also { it.bufferedMs = 5_000; it.videoDecoder = "OMX.realtek.video.decoder" }
        directPlayback(server, player, options = Playback.Options(watchNoPicture = true)).start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(3_000)
        assertEquals(1, server.sessionsAsked())
        advanceTimeBy(2_000)
        runCurrent()
        assertEquals(2, server.sessionsAsked())
        withContext(Dispatchers.Default) { delay(200) }
        assertTrue(server.bodies.any { "no_picture" in it && "\"decoder\":\"OMX.realtek.video.decoder\"" in it }, server.bodies.toString())
    }

    /** A slow link or a server behind keeps the buffer short: however long without a picture, that is no refusal. */
    @Test
    fun noPictureOnAShortBufferIsNoRefusal() = runTest {
        val server = Server(DIRECT, TEN_BIT)
        val player = Player().also { it.bufferedMs = 1_500 }
        directPlayback(server, player, options = Playback.Options(watchNoPicture = true)).start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(1, server.sessionsAsked())
        assertTrue(server.bodies.none { "no_picture" in it })
    }

    /**
     * A conversion the set never shows (AMD HEVC on the reference TV): said to the server first, which learns it and
     * sends another chain (ADR 0065), the declaration unchanged; the same again, and its codec goes, once.
     */
    @Test
    fun aConversionWithNoPictureIsToldThenDropped() = runTest {
        val hevc = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"transcode\",\"output\":{\"video_codec\":\"hevc\"}")
        val server = Server(hevc, TEN_BIT)
        val player = Player().also { it.bufferedMs = 5_000 }
        directPlayback(server, player, options = Playback.Options(watchNoPicture = true)).start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals(2, server.sessionsAsked())
        assertTrue("\"codec\":\"hevc\"" in server.bodies.last { "capabilities" in it }, "the server chooses again first")
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals(3, server.sessionsAsked())
        assertTrue("\"codec\":\"hevc\"" !in server.bodies.last { "capabilities" in it })
        withContext(Dispatchers.Default) { delay(200) }
        assertTrue(server.bodies.count { "no_picture" in it && "conversion to hevc" in it } == 2, server.bodies.toString())
        advanceTimeBy(30_000)
        runCurrent()
        assertEquals(3, server.sessionsAsked(), "not again")
    }

    /** The new session takes a moment to come: the watch says it once, not again on the next tick (seen on the TV). */
    @Test
    fun noPictureIsSaidOncePerSession() = runTest {
        val hevc = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"transcode\",\"output\":{\"video_codec\":\"hevc\"}")
        val h264 = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"transcode\",\"output\":{\"video_codec\":\"h264\"}")
        val server = Server(hevc, TEN_BIT).also { it.sessionDelayMs = 3_000; it.later = h264 }
        val player = Player().also { it.bufferedMs = 5_000 }
        directPlayback(server, player, options = Playback.Options(watchNoPicture = true)).start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(20_000)
        runCurrent()
        withContext(Dispatchers.Default) { delay(200) }
        assertEquals(1, server.bodies.count { "no_picture" in it }, server.bodies.toString())
        assertTrue(server.bodies.filter { "capabilities" in it }.all { "\"codec\":\"hevc\"" in it }, "hevc still declared: the server chooses")
    }

    /** Converted to H.264 already, nothing is left to convert to: the watch leaves it. */
    @Test
    fun aConversionToH264IsLeftAlone() = runTest {
        val h264 = DIRECT.replace("\"mode\":\"direct_play\"", "\"mode\":\"transcode\",\"output\":{\"video_codec\":\"h264\"}")
        val server = Server(h264, TEN_BIT)
        val player = Player().also { it.bufferedMs = 5_000 }
        directPlayback(server, player, options = Playback.Options(watchNoPicture = true)).start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(30_000)
        runCurrent()
        assertEquals(1, server.sessionsAsked())
    }

    /** Held on the last picture at the very end without the player saying so: after 6 s, that is the end. */
    @Test
    fun aStallAtTheEndIsTheEnd() = runTest {
        val player = Player().also { it.playing = false; it.positionMs = 7_199_000 }
        val p = directPlayback(Server(DIRECT), player, options = Playback.Options(watchStallAtEnd = true))
        p.start("itm_1", null, fromStart = true)
        runCurrent()
        advanceTimeBy(5_000)
        assertTrue(p.phase.value is Playback.Phase.Playing)
        advanceTimeBy(2_000)
        assertEquals(Playback.Phase.Ended, p.phase.value)
    }
}
