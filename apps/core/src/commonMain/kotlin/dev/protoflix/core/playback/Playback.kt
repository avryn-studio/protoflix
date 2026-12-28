package dev.protoflix.core.playback

import dev.protoflix.core.api.SubtitleAddRequest
import dev.protoflix.core.api.SubtitleResult
import dev.protoflix.core.api.SubtitleSearch
import dev.protoflix.core.api.SubtitleSearchRequest
import dev.protoflix.core.api.AdaptAdvice
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.ClientError
import dev.protoflix.core.api.probeLink
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Marker
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.Preferences
import dev.protoflix.core.api.ProgressReport
import dev.protoflix.core.api.SessionRequest
import dev.protoflix.core.api.Track
import dev.protoflix.core.api.VideoCap
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.Version
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

/**
 * One playback from request to close, for any app on any platform: the session with the server, and the platform's
 * [player] under it. The server decides what is sent and says why; this class never re-decides, it only follows.
 *
 * The same rules as the TV's controller (apps/tv, PlaybackController), which is to move onto this one:
 * - the film's time is the session's `timeline_offset_ms` plus the player's;
 * - a jump inside what is converted is the player's; beyond, `PATCH` then a new playlist, once the finger rests;
 * - audio, quality or a bitmap subtitle: a new session at the same place, the old one kept until it is accepted;
 * - text subtitles are read here, and asked again while the server says they are incomplete;
 * - a decoder that fails is taken out of the declaration for the visit; a server that restarts is waited for.
 *
 * [capabilities] says what this device plays, without the codecs given to it; [now] is wall-clock milliseconds.
 */
@OptIn(ExperimentalTime::class)
class Playback(
    private val api: Api,
    private val player: MediaPlayer,
    private val capabilities: (withoutCodecs: Set<String>) -> Capabilities,
    private val scope: CoroutineScope,
    private val now: () -> Long = { Clock.System.now().toEpochMilliseconds() },
    /** Measures the link before a first session in « auto » (the web's probe); null measures nothing. */
    private val measureLink: (suspend () -> Long?)? = { api.probeLink() },
    private val options: Options = Options(),
) {
    /** What a TV asks beyond the phone's ways; every default is the phone's. */
    data class Options(
        /** A decoder that fails in a remux is avoided too, not only in a file sent as it is: a remux copies the picture. */
        val retryInRemux: Boolean = false,
        /**
         * A set that takes the file, fills its buffer and never shows a picture, without an error: some decoders claim
         * a picture they cannot draw (a 4K HDR film on a Xiaomi TV, 2026-11-20). After 12 s with 3 s of the film in
         * hand and no picture, the picture is asked of the server instead, once per codec.
         */
        val watchNoPicture: Boolean = false,
        /** Held on its last picture without ever saying it ended, at the very end of the film, for 6 s: the end. */
        val watchStallAtEnd: Boolean = false,
        /** The next episode prepared from its start (the TV's chain), not from where it was left. */
        val nextFromStart: Boolean = false,
        /** The next episode's first seconds read ahead into memory; off where RAM is short (the TV). */
        val prefetchNext: Boolean = true,
        /** An intro is jumped over by itself while playing, when this says so (read at each tick). */
        val skipIntro: () -> Boolean = { false },
        /** The account's preferences as the sitting changes them (the TV's choices kept from one episode to the next). */
        val preferences: (Preferences) -> Preferences = { it },
    )

    sealed interface Phase {
        data object Loading : Phase
        data object Playing : Phase
        data class Failed(val error: Throwable) : Phase
        data object Ended : Phase
    }

    private val _phase = MutableStateFlow<Phase>(Phase.Loading)
    val phase: StateFlow<Phase> = _phase.asStateFlow()
    private val _session = MutableStateFlow<PlaybackSession?>(null)
    val session: StateFlow<PlaybackSession?> = _session.asStateFlow()
    private val _detail = MutableStateFlow<Detail?>(null)
    val detail: StateFlow<Detail?> = _detail.asStateFlow()
    private val _version = MutableStateFlow<Version?>(null)
    val version: StateFlow<Version?> = _version.asStateFlow()
    private val _audio = MutableStateFlow<Track?>(null)
    val audioTrack: StateFlow<Track?> = _audio.asStateFlow()
    private val _subtitle = MutableStateFlow<Track?>(null)
    val subtitleTrack: StateFlow<Track?> = _subtitle.asStateFlow()
    private val _quality = MutableStateFlow("auto")
    val quality: StateFlow<String> = _quality.asStateFlow()
    private val _cues = MutableStateFlow<List<Cue>>(emptyList())
    val cues: StateFlow<List<Cue>> = _cues.asStateFlow()
    private val _playing = MutableStateFlow(false)
    val isPlaying: StateFlow<Boolean> = _playing.asStateFlow()
    private val _buffering = MutableStateFlow(true)
    val buffering: StateFlow<Boolean> = _buffering.asStateFlow()
    private val _pictured = MutableStateFlow(false)
    /** The first picture has been shown: the opening is over, whatever a later stall does. */
    val pictured: StateFlow<Boolean> = _pictured.asStateFlow()
    private val _position = MutableStateFlow(0L)
    /** The film's position, twice a second, or where a jump is going. */
    val position: StateFlow<Long> = _position.asStateFlow()
    private val _marker = MutableStateFlow<Marker?>(null)
    val marker: StateFlow<Marker?> = _marker.asStateFlow()
    private val _next = MutableStateFlow<Item?>(null)
    val nextEpisode: StateFlow<Item?> = _next.asStateFlow()
    private val _series = MutableStateFlow<Detail?>(null)
    /** An episode's series: its title and logo belong to it. */
    val series: StateFlow<Detail?> = _series.asStateFlow()
    private val _serverBehind = MutableStateFlow<String?>(null)
    /** The session the server said the player waits for: its processor does not keep up with the conversion. */
    val serverBehind: StateFlow<String?> = _serverBehind.asStateFlow()
    private val _lowered = MutableStateFlow<Lowered?>(null)
    /** « Jamais de pause » lowered this session's picture, to this height: the player says it once per height. */
    val lowered: StateFlow<Lowered?> = _lowered.asStateFlow()
    private val _resumedFrom = MutableStateFlow<Long?>(null)
    /** Where a film picked up again began, for the few seconds the player offers to start over; null otherwise. */
    val resumedFrom: StateFlow<Long?> = _resumedFrom.asStateFlow()
    private val _episodes = MutableStateFlow<List<Item>>(emptyList())
    /** An episode's series, all its episodes in order, once known. */
    val episodes: StateFlow<List<Item>> = _episodes.asStateFlow()
    private val _season = MutableStateFlow<Item?>(null)
    /** The season of the episode playing, once known. */
    val season: StateFlow<Item?> = _season.asStateFlow()
    private var seasons: Map<String, Item> = emptyMap()
    private val _videoSize = MutableStateFlow<Pair<Int, Int>?>(null)
    /** The picture's size as shown, pixel ratio applied. */
    val videoSize: StateFlow<Pair<Int, Int>?> = _videoSize.asStateFlow()

    val duration: Long get() = _session.value?.duration_ms?.takeIf { it > 0 } ?: _detail.value?.duration_ms ?: 0

    private val failedCodecs = HashSet<String>()
    /**
     * H.264 is what the server converts into: a stream of it that failed is not taken off whole (the server would have
     * nothing left to convert to), only what it had that the rest has not: its bit depth, else its size.
     */
    private var failedTarget: Track? = null
    /** Sessions reopened after a refused request, lately: a server that keeps refusing is not asked forever. */
    private val refusals = ArrayDeque<Long>()
    /** The app is in the background: nothing reopens, nothing plays until it comes back. */
    private var suspended = false
    /** The automatic quality's limit (ADR 0026): null while the server advised nothing; 0, no limit at all, the file as it is. */
    private var rateLimit: Long? = null
    private var measuredBps = 0L
    private var lastJump = 0L
    private var seq = 0L
    private var preferences = Preferences()
    private var currentItem: String? = null
    private var currentParent: String? = null
    private var suspendedAt: Long? = null
    private var stuckRetries = 0
    // The app's own decoder fell behind once: the platform has already lowered its declaration for good (ADR 0042).
    private var tooSlowOnce = false
    /** When the current media was handed to the player: the start of the no-picture watch. */
    private var attachedAt: Long? = null
    /** Since when the decoder has had [NO_PICTURE_BUFFER_MS] of film in hand without a picture. */
    private var fedAt: Long? = null
    /** Said for this session already: once, until the next one attaches (the switch takes a moment). */
    private var noPictureSaid = false
    /** Conversions said to show nothing during this visit, by output codec. */
    private val reportedConversions = HashSet<String>()
    private var stalledAtEndSince = 0L
    /** The last failure told to the server, which the session's close waits for. */
    private var errorSent: Job? = null

    // One exchange with the server at a time: a held finger must not become a burst of sessions, each with its conversion.
    private val opening = Mutex()
    private var switchJob: Job? = null
    private var seekJob: Job? = null
    private var subtitleJob: Job? = null
    private var tickJob: Job? = null

    /** Where a jump still on its way to the server is going: the next one counts from there. */
    private var seekTarget: Long? = null

    /** Where a session just opened begins, until the player holds it: its position is still the former one's. */
    private var landing: Long? = null

    /** Closing outlives the screen: a session the server made must be ended even as the page goes. */
    private val closer = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    init {
        player.listener = object : MediaPlayer.Listener {
            override fun onPlayingChanged(playing: Boolean) {
                _playing.value = playing
                report(if (playing) "playing" else if (waitingForData()) "buffering" else "paused")
            }

            override fun onState(state: MediaPlayer.State) {
                _buffering.value = state == MediaPlayer.State.Buffering || state == MediaPlayer.State.Idle
                if (state == MediaPlayer.State.Ended) reachedEnd()
            }

            override fun onReport(code: String, detail: String) = reportError(code, detail)

            override fun onFirstFrame() {
                _pictured.value = true
            }

            override fun onVideoSize(width: Int, height: Int, pixelRatio: Float) {
                if (width > 0 && height > 0) _videoSize.value = (width * pixelRatio).toInt() to height
            }

            override fun onSeeked() {
                lastJump = now()
            }

            override fun onAudioTracks() = selectAudioInFile()

            override fun onFailure(failure: MediaPlayer.Failure) {
                if (suspended) return
                val s = _session.value
                val video = _version.value?.video?.firstOrNull()
                val audioCodec = _audio.value?.codec
                val direct = s?.mode == "direct_play" || (options.retryInRemux && s != null && s.mode != "transcode")
                // The sound the set claimed and could not play: tried again here first (stereo, FFmpeg), the server then.
                if (failure is MediaPlayer.Failure.Decoder && failure.audio && direct && audioCodec != null) {
                    player.retryAudioHere()?.let { step ->
                        reportError("audio_failed", "$audioCodec: ${failure.detail.orEmpty()}; tried again here: $step")
                        return
                    }
                }
                reportFailure(failure)
                when {
                    // Too slow: ask again with the lowered declaration (the platform remembers it), so the server
                    // converts. A second time, the declaration did not change: as the picture's decoder failing.
                    failure is MediaPlayer.Failure.TooSlow && direct && !tooSlowOnce -> {
                        tooSlowOnce = true
                        switchSession(aimedPosition())
                    }
                    // The sound's decoder: its codec goes, the picture stays as it is.
                    failure is MediaPlayer.Failure.Decoder && failure.audio && direct && audioCodec != null && failedCodecs.add(audioCodec) ->
                        switchSession(aimedPosition())
                    (failure is MediaPlayer.Failure.Decoder && !failure.audio || failure is MediaPlayer.Failure.TooSlow) && direct &&
                        video?.codec != null && avoid(video) ->
                        switchSession(aimedPosition())
                    failure is MediaPlayer.Failure.Network && !refusedTooOften() -> s?.let { afterNetworkFailure(it.id) } ?: switchSession(aimedPosition())
                    failure is MediaPlayer.Failure.Stuck && stuckRetries < MAX_STUCK_RETRIES -> {
                        stuckRetries++
                        scope.launch {
                            delay(STUCK_RETRY_MS)
                            player.retry()
                        }
                    }
                    else -> _phase.value = Phase.Failed(PlayerFailed(failure))
                }
            }
        }
    }

    /**
     * What failed on this device, said to the server with the current state (event client_error, read by the doctor):
     * decoders and the player's own errors; the network and a list that stopped growing are the server's to see.
     */
    private fun reportFailure(failure: MediaPlayer.Failure) {
        val s = _session.value ?: return
        val video = _version.value?.video?.firstOrNull()
        val audio = _audio.value
        val (code, detail) = when (failure) {
            is MediaPlayer.Failure.Decoder ->
                if (failure.audio) "audio_failed" to listOfNotNull(audio?.codec, audio?.channels?.let { "${it} ch" }, failure.detail).joinToString(" ")
                else "decoder_failed" to listOfNotNull(video?.codec, video?.profile, video?.let { v -> if (v.width != null && v.height != null) "${v.width}x${v.height}" else null }, failure.detail).joinToString(" ")
            MediaPlayer.Failure.TooSlow -> "decoder_failed" to listOfNotNull(video?.codec, "too slow").joinToString(" ")
            is MediaPlayer.Failure.Other -> "player_error" to (failure.cause?.message ?: failure.cause?.let { it::class.simpleName } ?: "")
            else -> return
        }
        reportError(code, detail)
    }

    /** Said once to the server, beside the heartbeats; an older server refuses the field, and that is fine. */
    private fun reportError(code: String, detail: String, decoder: String? = null) {
        val s = _session.value ?: return
        seq++
        val error = ClientError(code, detail.take(200), decoder?.take(100))
        val report = ProgressReport(filmPosition(), if (player.isPlaying) "playing" else "buffering", seq, stamp(), error = error)
        errorSent = closer.launch { runCatching { api.reportProgress(s.id, report) } }
    }

    /**
     * The player has nothing more to play. A file sent as it is has really ended, unless it stopped long before its
     * end (EndVerdict): then this device could not read it, and the server converts it. A conversion's list also ends
     * when its encoder stops early (moved by a jump): the server says whether the film was all converted, else it
     * goes on from here.
     */
    private fun reachedEnd() {
        val s = _session.value ?: return
        if (_phase.value !is Phase.Playing) return
        when (endVerdict(s.mode, s.output_complete, filmPosition(), duration)) {
            EndVerdict.Ended -> ended()
            EndVerdict.Unreadable -> {
                val video = _version.value?.video?.firstOrNull()
                if (video?.codec != null && avoid(video)) {
                    reportError("ended_early", "${video.codec}: ended at ${filmPosition()} ms of $duration ms")
                    switchSession(aimedPosition())
                } else _phase.value = Phase.Failed(IllegalStateException("playback ended at ${filmPosition()} ms of $duration ms"))
            }
            EndVerdict.AskServer -> scope.launch {
                val done = try {
                    api.session(s.id).output_complete
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    false
                }
                if (_session.value?.id != s.id || _phase.value !is Phase.Playing) return@launch
                if (done || filmPosition() >= duration - END_SLACK_MS) ended() else switchSession(aimedPosition())
            }
        }
    }

    /**
     * See [Options.watchNoPicture]. Only a decoder that has the data counts: [NO_PICTURE_BUFFER_MS] of film in hand
     * for [NO_PICTURE_FED_MS] without a picture, never a slow link or a server behind (the buffer stays short then).
     * Told so, the server keeps what this device never shows and stops sending it (ADR 0065).
     */
    private fun noPictureWatch(t: Long) {
        if (!options.watchNoPicture) return
        val s = _session.value ?: return
        val video = _version.value?.video?.firstOrNull() ?: return
        if (_pictured.value || _phase.value !is Phase.Playing || noPictureSaid) return
        if (player.bufferedMs < NO_PICTURE_BUFFER_MS) {
            fedAt = null
            return
        }
        val fed = fedAt ?: t.also { fedAt = it }
        if (t - fed < NO_PICTURE_FED_MS) return
        val waited = "${player.bufferedMs} ms buffered, no picture ${(t - (attachedAt ?: t)) / 1000} s after the start"
        if (s.mode == "transcode") {
            // A conversion the set takes and never shows: the AMD card's HEVC on the reference TV's Realtek decoder,
            // 8 or 10 bits, sound alone under the curtain (2026-12-10). The server, told once, sends another chain
            // or codec; the same again (a server that does not learn) and the codec goes: H.264 is left.
            val out = s.output?.video_codec ?: return
            if (out == CONVERSION_TARGET) return
            if (!reportedConversions.add(out) && !failedCodecs.add(out)) return
            noPictureSaid = true
            reportError("no_picture", "conversion to $out: $waited", player.videoDecoder)
            switchSession(aimedPosition())
            return
        }
        if (video.codec == null || !avoid(video)) return
        noPictureSaid = true
        reportError("no_picture", "${video.codec} ${video.profile.orEmpty()} ${video.width}x${video.height}: $waited", player.videoDecoder)
        switchSession(aimedPosition())
    }

    /** See [Options.watchStallAtEnd]. */
    private fun stallAtEndWatch(t: Long) {
        if (!options.watchStallAtEnd) return
        val atEnd = _phase.value is Phase.Playing && player.playWhenReady && !player.isPlaying && duration > 0 &&
            filmPosition() >= duration - END_SLACK_MS
        if (!atEnd) { stalledAtEndSince = 0L; return }
        if (stalledAtEndSince == 0L) { stalledAtEndSince = t; return }
        if (t - stalledAtEndSince >= STALL_AT_END_MS) { stalledAtEndSince = 0L; reachedEnd() }
    }

    /**
     * Opens the next episode's session now, as its player will open it (same version, tracks, start, quality), beside
     * the one playing: the server converts it during the countdown, and it starts at once (NextUp).
     */
    fun prepareNext() {
        val next = _next.value ?: return
        val follows = _session.value?.id
        val limit = rateLimit
        val quality = _quality.value
        val prefs = options.preferences(preferences)
        val fromStart = options.nextFromStart
        NextUp.prepare(api, next.id, limit, prefetch = options.prefetchNext) {
            val d = api.detail(next.id)
            val v = d.version
            val t = pickTracks(v?.audio.orEmpty(), v?.subtitles.orEmpty(), prefs)
            val burn = t.subtitle?.takeIf { it.subtitle_format == "bitmap" }
            val from = if (fromStart) 0L else d.progress?.takeIf { !it.completed }?.position_ms ?: 0L
            // The link as the episode in course was opened under it: the probe's, while kept.
            val link = limit ?: kept()?.takeIf { quality == "auto" }
            val caps = declaration().under(link)
            SessionRequest(next.id, v?.id, from, t.audio?.id, burn?.id, quality, caps, follows = follows) to
                NextUp.Wish(next.id, v?.id, t.audio?.id, burn?.id, quality, from, api.pass)
        }
    }

    /** The countdown was refused, or the player left elsewhere: what was prepared is closed. */
    fun dropNext() = NextUp.drop(_next.value?.id)

    /** The end of the film: reported, and shown. */
    private fun ended() {
        report("paused")
        _phase.value = Phase.Ended
        // The episodes were not known yet: asked again, the next one is offered once they are.
        val item = currentItem
        val parent = currentParent
        if (_next.value == null && item != null && parent != null) scope.launch { loadNext(item, parent) }
    }

    /** The season an episode of this series belongs to, once the episodes are known. */
    fun seasonOf(itemId: String): Item? = seasons[itemId]

    /** Takes [video] off the next declaration; false when it already was (the failure is then final). */
    private fun avoid(video: Track): Boolean {
        val codec = video.codec ?: return false
        if (codec != CONVERSION_TARGET) return failedCodecs.add(codec)
        if (failedTarget == video) return false
        failedTarget = video
        return true
    }

    /** The declaration for the next session: the platform's, less what failed during this visit. */
    private fun declaration(): Capabilities {
        val c = capabilities(failedCodecs)
        val failed = failedTarget ?: return c
        return c.copy(video = c.video.map { v -> if (v.codec == CONVERSION_TARGET) narrowed(v, failed) else v })
    }

    /** [v] without what [failed] had: its bit depth if above 8, else its size, one step down. */
    private fun narrowed(v: VideoCap, failed: Track): VideoCap {
        val depth = failed.bit_depth ?: 8
        val depths = v.bit_depths ?: listOf(8)
        if (depth > 8 && depth in depths && depths.size > 1) return v.copy(bit_depths = depths - depth)
        val below = SIZES.firstOrNull { it < (failed.height ?: 0) } ?: SIZES.last()
        return v.copy(max_height = below, max_width = below * 16 / 9)
    }

    /** Three sessions reopened after refusals within two minutes: the server keeps refusing, the screen says so. */
    private fun refusedTooOften(): Boolean {
        val t = now()
        while (refusals.isNotEmpty() && t - refusals.first() > REFUSAL_WINDOW_MS) refusals.removeFirst()
        if (refusals.size >= MAX_REFUSALS) return true
        refusals.addLast(t)
        return false
    }

    /** A refused media request may mean an administrator stopped this session: then stop too, never reopen. */
    private fun afterNetworkFailure(sessionId: String) {
        // During a jump the stream before is gone from the server, and its failure says nothing of the new one's.
        val at = aimedPosition()
        val attached = attachedAt
        scope.launch {
            val stopped = try {
                api.session(sessionId)
                false
            } catch (e: ApiError) {
                e.code == STOPPED
            } catch (_: Exception) {
                false
            }
            when {
                stopped -> stoppedByAdmin(sessionId)
                attachedAt != attached -> Unit // the jump's own stream came meanwhile
                else -> switchSession(seekTarget ?: at)
            }
        }
    }

    private fun stoppedByAdmin(sessionId: String) {
        if (_session.value?.id != sessionId) return
        seekJob?.cancel()
        switchJob?.cancel()
        player.playWhenReady = false
        _session.value = null
        _phase.value = Phase.Failed(ApiError(409, STOPPED))
    }

    /** What the player could not do, as an error the screen can name. */
    class PlayerFailed(val failure: MediaPlayer.Failure) : Exception(failure.toString())

    /** The film's time: an HLS output starts at the session's offset, a direct file at zero. */
    fun filmPosition(): Long = landing ?: (_session.value?.timeline_offset_ms ?: 0L) + player.positionMs.coerceAtLeast(0)

    /** The player's own clock, the one subtitle cues are written on. */
    fun playerClock(): Long = player.positionMs.coerceAtLeast(0)

    /**
     * Opens [itemId], from where the viewer stopped unless [fromStart], or at [atMs] when given (another device's
     * place). [parentId] is an episode's series; [quality], when given, is the one to start in.
     */
    fun start(itemId: String, parentId: String?, fromStart: Boolean, atMs: Long? = null, quality: String? = null) {
        currentItem = itemId
        currentParent = parentId
        quality?.let { _quality.value = it }
        _phase.value = Phase.Loading
        _pictured.value = false
        player.newTitle()
        tick()
        scope.launch {
            try {
                val d = patiently { api.detail(itemId) }
                _detail.value = d
                if (parentId != null) {
                    launch { runCatching { _series.value = api.detail(parentId) } }
                    launch { loadNext(itemId, parentId) }
                }
                val v = d.version
                _version.value = v
                preferences = runCatching { api.preferences() }.getOrDefault(Preferences())
                val first = pickTracks(v?.audio.orEmpty(), v?.subtitles.orEmpty(), options.preferences(preferences))
                _audio.value = first.audio
                _subtitle.value = first.subtitle
                val from = atMs ?: if (fromStart) 0L else d.progress?.takeIf { !it.completed }?.position_ms ?: 0L
                _resumedFrom.value = from.takeIf { atMs == null && !fromStart && it > RESUME_OFFER_MS }
                opening.withLock { open(from) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _phase.value = Phase.Failed(e)
            }
        }
    }

    private fun tick() {
        tickJob?.cancel()
        tickJob = scope.launch {
            var lastHeartbeat = 0L
            while (true) {
                delay(500)
                val p = filmPosition()
                _position.value = seekTarget ?: p
                val m = _version.value?.markers?.firstOrNull { p >= it.start_ms && p < it.end_ms - 1000 }
                _marker.value = m
                if (m != null && m.kind == "intro" && player.isPlaying && options.skipIntro()) seekTo(m.end_ms)
                val t = now()
                noPictureWatch(t)
                stallAtEndWatch(t)
                val waiting = waitingForData()
                if ((player.isPlaying || waiting) && t - lastHeartbeat > 10_000) {
                    lastHeartbeat = t
                    report(if (waiting) "buffering" else "playing")
                }
            }
        }
    }

    /** A server that restarts is back within seconds: the viewer waits a moment rather than reads an error. */
    private suspend fun <T> patiently(call: suspend () -> T): T {
        repeat(5) {
            try {
                return call()
            } catch (_: Unreachable) {
                delay(2000)
            }
        }
        return call()
    }

    private suspend fun open(fromMs: Long) {
        val v = _version.value
        // A bitmap track must be burnt in by the server; a text track is drawn by the app and needs nothing from it.
        val burn = _subtitle.value?.takeIf { it.subtitle_format == "bitmap" }
        val previous = _session.value
        val item = _detail.value?.id ?: currentItem!!
        val prepared = if (previous == null) {
            NextUp.take(NextUp.Wish(item, v?.id, _audio.value?.id, burn?.id, _quality.value, fromMs, api.pass))?.also {
                // Under the limit the previous episode had learned, as the prepared session was asked.
                rateLimit = NextUp.carriedLimit
            }
        } else null
        // « Auto » with nothing learnt yet: the link measured first, as the web and the TV do, so a film the link
        // cannot carry is converted from the start rather than stopped seconds in. Only before a first session: a
        // stream already playing would race the probe and lower its measure.
        // Once the server advised, its word alone counts, « no limit » too: the probe it contradicted is not taken up again.
        val link = rateLimit ?: if (prepared == null && _quality.value == "auto") kept() ?: if (previous == null) probed() else null else null
        // Once asked, the answer is awaited even by a change of mind: a session the server made must be used or closed.
        val s = prepared ?: withContext(NonCancellable) {
            patiently {
                api.startSession(
                    SessionRequest(
                        item_id = item,
                        version_id = v?.id,
                        start_position_ms = fromMs,
                        audio_track_id = _audio.value?.id,
                        subtitle_track_id = burn?.id,
                        quality = _quality.value,
                        capabilities = declaration().under(link),
                    ),
                )
            }
        }
        if (!currentCoroutineContext().isActive) {
            closeSession(s.id, null)
            return
        }
        attach(s, fromMs)
        if (previous != null && previous.id != s.id) closeSession(previous.id, null)
    }

    /** This declaration under [limit]; null or 0: none. */
    private fun Capabilities.under(limit: Long?) = if (limit != null && limit > 0) copy(max_bitrate_bps = limit) else this

    /** The probe's answer while it is kept ([PROBE_KEPT_MS], as the web's); null otherwise. */
    private fun kept(): Long? = LinkMemory.probe?.takeIf { now() - it.second < PROBE_KEPT_MS }?.first

    /** Measures the link now, and keeps the answer; null when nothing came (the server then picks as before). */
    private suspend fun probed(): Long? {
        val bps = measureLink?.invoke() ?: return null
        LinkMemory.probe = bps to now()
        if (LinkMemory.lastBps == 0L) LinkMemory.lastBps = bps
        return bps
    }

    private fun attach(s: PlaybackSession, fromMs: Long) {
        // Gone to the background while it was being asked for: closed, and asked again on the way back.
        if (suspended) {
            suspendedAt = fromMs
            closeSession(s.id, null)
            return
        }
        // Paused, then another language, quality or place: it stays paused there. A new title, a retry and the way
        // back from the background play.
        val stays = _session.value != null && _phase.value is Phase.Playing && !player.playWhenReady
        landing = fromMs
        _session.value = s
        noteLowered(s.id, s.lowered)
        lastJump = now()
        attachedAt = now()
        fedAt = null
        noPictureSaid = false
        seq = 0
        seekTarget = null
        stuckRetries = 0
        player.setToken(TOKEN_PATH.find(s.delivery.url)?.groupValues?.get(1))
        val hls = s.delivery.protocol.startsWith("hls")
        // A tight link, as the web's start buffer (adaptive.ts) and the TV: a stream that takes more than three
        // quarters of what was last measured (here, or by the episode before) starts on 4 s of buffer, not on one
        // segment that runs out 2 s later.
        val stream = s.output?.bitrate_bps ?: 0L
        val linkBps = measuredBps.takeIf { it > 0 } ?: LinkMemory.lastBps
        val tight = stream > 0 && linkBps > 0 && stream > TIGHT_SHARE * linkBps
        player.holdStart(if (tight) HOLD_BUFFER_MS else 0, HOLD_MAX_MS)
        player.load(api.absolute(s.delivery.url), hls = hls, growing = hls && !s.output_complete, startMs = (fromMs - s.timeline_offset_ms).coerceAtLeast(0))
        landing = null
        player.playWhenReady = !stays
        _phase.value = Phase.Playing
        loadSubtitles()
        scheduleRenewal(s)
    }

    private fun scheduleRenewal(s: PlaybackSession) {
        val wait = s.renew_after_ms ?: return
        scope.launch {
            delay(wait)
            if (_session.value?.id != s.id) return@launch
            runCatching { api.session(s.id) }.onSuccess { renewed ->
                if (_session.value?.id == s.id) {
                    TOKEN_PATH.find(renewed.delivery.url)?.groupValues?.get(1)?.let(player::setToken)
                    scheduleRenewal(renewed)
                }
            }.onFailure { e ->
                if (e !is ApiError || _session.value?.id != s.id) return@onFailure
                // The server ended it at the renewal: opened at home, renewed from outside above the account's remote
                // quality cap (audit V1, 11.1). A new session at the same place, which gets the cap; no error shown.
                if (e.code == "session_ended") switchSession(aimedPosition())
                if (e.code == STOPPED) stoppedByAdmin(s.id)
            }
        }
    }

    /** A file sent whole holds every audio track: the chosen one is picked in it, whatever the device would prefer. */
    private fun selectAudioInFile() {
        if (_session.value?.mode != "direct_play") return
        val wanted = _audio.value ?: return
        val listed = _version.value?.audio.orEmpty()
        player.selectAudio(listed.indexOfFirst { it.id == wanted.id }, listed.size, wanted.language)
    }

    /** The wish to play, which a wait for data does not change. */
    val wantsPlay: Boolean get() = player.playWhenReady

    /** Where the film is going: a jump the server is still preparing counts already. */
    fun aimedPosition(): Long = seekTarget ?: filmPosition()

    /** Synced playback's small catch-ups (ADR 0064). */
    fun setSpeed(speed: Float) = player.setSpeed(speed)

    fun togglePause() {
        player.playWhenReady = !player.isPlaying
    }

    fun play() {
        player.playWhenReady = true
    }

    fun pause() {
        player.playWhenReady = false
    }

    /** From the top, after the end: the same session, the file or its finished conversion. */
    fun replay() {
        _phase.value = Phase.Playing
        seekTo(0)
        player.playWhenReady = true
    }

    /** A jump counted from where the film is going, not where it still is. */
    fun seekBy(deltaMs: Long) = seekTo((seekTarget ?: filmPosition()) + deltaMs)

    /** From the very beginning, as from the title page's button. */
    fun startOver() {
        _resumedFrom.value = null
        seekTo(0)
    }

    fun dismissResume() {
        _resumedFrom.value = null
    }

    fun seekTo(targetMs: Long) {
        _resumedFrom.value = null
        val s = _session.value ?: return
        val target = targetMs.coerceIn(0, duration.takeIf { it > 0 } ?: Long.MAX_VALUE)
        _position.value = target
        seekJob?.cancel()
        seekTarget = null
        if (s.mode == "direct_play" || s.output_complete) {
            player.seekTo((target - s.timeline_offset_ms).coerceAtLeast(0))
            return
        }
        val relative = target - s.timeline_offset_ms
        val produced = player.knownDurationMs ?: 0L
        if (relative in 0..produced) {
            player.seekTo(relative)
        } else {
            // Beyond what has been converted: the server restarts there and gives a new playlist, once the finger
            // rests, since each restart costs it a conversion.
            _buffering.value = true
            seekTarget = target
            _position.value = target
            seekJob = scope.launch {
                delay(SEEK_REST_MS)
                opening.withLock {
                    val current = _session.value ?: return@withLock
                    try {
                        val moved = withContext(NonCancellable) { api.seekSession(current.id, target) }
                        currentCoroutineContext().ensureActive()
                        attach(moved, target)
                    } catch (e: CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        reopen(target)
                    }
                }
            }
        }
    }

    /** A new session at the same place: audio, burnt-in subtitles or quality changed, or the old one was lost. */
    private fun switchSession(atMs: Long) {
        if (suspended) return
        seekJob?.cancel()
        seekTarget = null
        switchJob?.cancel()
        switchJob = scope.launch { opening.withLock { reopen(atMs) } }
    }

    private suspend fun reopen(atMs: Long) {
        try {
            _buffering.value = true
            open(atMs)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _phase.value = Phase.Failed(e)
        }
    }

    /** After a failure: the same title at the same place. */
    fun retry() {
        val at = aimedPosition()
        _phase.value = Phase.Loading
        if (_detail.value == null) currentItem?.let { start(it, _series.value?.id, false) } else switchSession(at)
    }

    fun chooseAudio(track: Track) {
        if (track.id == _audio.value?.id) return
        _audio.value = track
        switchSession(aimedPosition())
    }

    fun chooseSubtitle(track: Track?) {
        val wasBurnt = _subtitle.value?.subtitle_format == "bitmap"
        _subtitle.value = track
        if (wasBurnt || track?.subtitle_format == "bitmap") switchSession(aimedPosition()) else loadSubtitles()
    }

    /** The languages to look for online: the account's subtitle languages, else [fallback] (the interface's). */
    fun subtitleLanguages(fallback: String): List<String> =
        preferences.subtitle_languages.map { it.lowercase() }.filter { LANGUAGE.matches(it) }.ifEmpty { listOf(fallback) }.distinct().take(5)

    /** Subtitles for this file, by the server's subtitle module; 409 subtitles_unavailable without it. */
    suspend fun searchSubtitles(languages: List<String>): SubtitleSearch {
        val d = _detail.value ?: throw IllegalStateException("no title")
        return api.searchSubtitles(d.id, SubtitleSearchRequest(_version.value?.id, languages))
    }

    /** Fetched and kept by the server, then shown at once: a new session lists its file. */
    suspend fun addSubtitle(r: SubtitleResult) {
        val d = _detail.value ?: return
        val track = api.addSubtitle(d.id, SubtitleAddRequest(_version.value?.id, r.id, r.language, r.hearing_impaired))
        _version.value = _version.value?.let { v -> v.copy(subtitles = v.subtitles.filterNot { it.id == track.id } + track) }
        _subtitle.value = track
        switchSession(aimedPosition())
    }

    fun chooseQuality(value: String) {
        if (value == _quality.value) return
        _quality.value = value
        rateLimit = null
        switchSession(aimedPosition())
    }

    private fun loadSubtitles() {
        subtitleJob?.cancel()
        _cues.value = emptyList()
        val track = _subtitle.value
        val url = track?.let { t -> _session.value?.delivery?.subtitles?.firstOrNull { it.track_id == t.id }?.url }
        player.showText(url?.let(api::absolute), track?.language)
        if (url == null) return
        subtitleJob = scope.launch {
            var failures = 0
            while (true) {
                val complete = try {
                    val (body, done) = api.subtitles(url)
                    _cues.value = parseVtt(body)
                    failures = 0
                    done
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // A session gone or a network lost: asked again more slowly, then given up.
                    if (++failures >= MAX_SUBTITLE_FAILURES) break
                    false
                }
                if (complete) break
                // Still being extracted: asked again, the body then holds more lines.
                delay(SUBTITLE_POLL_MS * (1 shl failures.coerceAtMost(3)))
            }
        }
    }

    /** Without the episodes no next one is offered: asked again a few times rather than left empty after one failure. */
    private suspend fun loadNext(itemId: String, parentId: String) {
        repeat(3) { attempt ->
            val ok = try {
                val bySeason = HashMap<String, Item>()
                val all = api.children(parentId).items.flatMap { s ->
                    if (s.kind == "season") api.children(s.id).items.also { list ->
                        list.forEach { bySeason[it.id] = s }
                        if (list.any { it.id == itemId }) _season.value = s
                    } else listOf(s)
                }
                seasons = bySeason
                _episodes.value = all
                val i = all.indexOfFirst { it.id == itemId }
                _next.value = if (i >= 0) all.getOrNull(i + 1) else null
                true
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            if (ok) return
            delay(2_000L * (attempt + 1))
        }
    }

    /** Out of data while meant to play. Not after a jump: a seek always waits, and says nothing of the network. */
    private fun waitingForData(): Boolean =
        player.playWhenReady && player.state == MediaPlayer.State.Buffering && now() - lastJump > JUMP_SETTLES_MS

    /** The server decides, this applies: a new session at the same place. A quality chosen by hand never gets here. */
    private fun adapt(sessionId: String, advice: AdaptAdvice) {
        if (_session.value?.id != sessionId || _quality.value != "auto" || _phase.value !is Phase.Playing) return
        rateLimit = advice.max_bitrate_bps
        LinkMemory.probe = null // what was measured while playing says otherwise: the next film measures again
        switchSession(aimedPosition())
    }

    private fun stamp() = Clock.System.now().toString()

    private fun noteLowered(sessionId: String, size: dev.protoflix.core.api.LoweredSize?) {
        val h = size?.height ?: return
        if (h <= 0) return
        val was = _lowered.value
        if (was?.sessionId == sessionId && was.height == h) return
        _lowered.value = Lowered(sessionId, h)
    }

    private fun report(state: String) {
        val s = _session.value ?: return
        val at = filmPosition()
        seq++
        player.takeThroughput()?.let {
            measuredBps = it
            LinkMemory.lastBps = it
        }
        val report = ProgressReport(at, state, seq, stamp(), measuredBps.takeIf { it > 0 }, player.bufferedMs)
        closer.launch {
            try {
                val reply = api.reportProgress(s.id, report)
                if (reply?.server_behind == true) _serverBehind.value = s.id
                noteLowered(s.id, reply?.lowered)
                reply?.adapt?.let { advice -> scope.launch { adapt(s.id, advice) } }
            } catch (e: ApiError) {
                // A pause longer than the session's life: it restarts where it stood. An administrator's stop: it stops.
                if (e.code == "session_ended" && _session.value?.id == s.id) scope.launch { switchSession(at) }
                if (e.code == STOPPED) scope.launch { stoppedByAdmin(s.id) }
            } catch (_: Exception) {
            }
        }
    }

    private fun closeSession(id: String, finalReport: ProgressReport?) {
        val told = errorSent
        closer.launch {
            // An error told after the session ended is lost: the server keeps it only while the session lives.
            told?.join()
            finalReport?.let { runCatching { api.reportProgress(id, it) } }
            // A link that drops as the player closes would leave the session open five minutes, shown as playing:
            // the end is asked again a few times (seen 2026-11-27, two films « en cours » on one TV).
            for (wait in CLOSE_RETRIES_MS) {
                if (runCatching { api.endSession(id) }.isSuccess || wait == 0L) break
                delay(wait)
            }
        }
    }

    /** The app goes to the background: the conversion's slot must not wait five minutes to come free. */
    fun suspendPlayback() {
        suspended = true
        val s = _session.value
        val at = seekTarget ?: filmPosition()
        seekJob?.cancel()
        switchJob?.cancel()
        subtitleJob?.cancel()
        seekTarget = null
        // Stopped, not paused: a paused player keeps loading, and a refused request would bring the film back.
        player.playWhenReady = false
        player.stop()
        if (s == null) return
        suspendedAt = at
        closeSession(s.id, ProgressReport(at, "paused", seq + 1, stamp()))
        _session.value = null
    }

    fun resumePlayback() {
        suspended = false
        val at = suspendedAt ?: return
        suspendedAt = null
        switchSession(at)
    }

    /** Leaving the player: the position is kept by the server, the session freed. */
    fun release() {
        seekJob?.cancel()
        switchJob?.cancel()
        subtitleJob?.cancel()
        tickJob?.cancel()
        _session.value?.let { s -> closeSession(s.id, ProgressReport(filmPosition(), "paused", seq + 1, stamp())) }
        _session.value = null
        player.listener = null
        player.release()
    }

    private companion object {
        const val SEEK_REST_MS = 350L
        /** A film picked up beyond this offers to start over. */
        const val RESUME_OFFER_MS = 60_000L
        /** See noPictureWatch: a decoder fed this long without a picture shows nothing (measured, ADR 0065). */
        const val NO_PICTURE_FED_MS = 4_000L
        const val NO_PICTURE_BUFFER_MS = 3_000L
        const val STALL_AT_END_MS = 6_000L
        /** Waits between the asks to end a session, the last one 0: given up. */
        val CLOSE_RETRIES_MS = longArrayOf(2_000, 5_000, 15_000, 0)
        const val JUMP_SETTLES_MS = 5000L
        const val MAX_STUCK_RETRIES = 10
        const val STUCK_RETRY_MS = 600L

        /** What the server converts into (8-bit H.264): never taken off the declaration whole. */
        const val CONVERSION_TARGET = "h264"
        /** Heights a failed H.264 stream's size falls to. */
        val SIZES = listOf(1080, 720, 576, 480, 360)
        const val MAX_REFUSALS = 3
        const val REFUSAL_WINDOW_MS = 120_000L
        const val SUBTITLE_POLL_MS = 4000L
        const val MAX_SUBTITLE_FAILURES = 5
        /** The end of a conversion's list this close to the film's end is its end. */

        /** The server's code for a session an administrator stopped (DELETE /admin/sessions/{id}). */
        const val STOPPED = "session_stopped"

        /** A stream above this share of the measured link holds its start (the web's adaptive.ts). */
        const val TIGHT_SHARE = 0.75
        const val HOLD_BUFFER_MS = 4_000L
        const val HOLD_MAX_MS = 6_000L
        /** How long the link's probe stands for it, as on the web. */
        const val PROBE_KEPT_MS = 10 * 60_000L
    }
}

/** What this run of the app knows of the link, from one player to the next. Main thread. */
internal object LinkMemory {
    /** The last rate measured while playing. */
    var lastBps = 0L
    /** The probe's last answer and when it came (ms, Playback's clock). */
    var probe: Pair<Long, Long>? = null

    fun forget() {
        lastBps = 0L
        probe = null
    }
}


/** A language code as the subtitle search takes it: "fr", "pt-br". */
private val LANGUAGE = Regex("^[a-z]{2,3}(-[a-z]{2,4})?$")

/** « Jamais de pause » lowered a session's picture to this height (the server's `lowered`). */
data class Lowered(val sessionId: String, val height: Int)
