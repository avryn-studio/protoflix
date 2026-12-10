package dev.protoflix.tv.ui.player

import android.content.Context
import android.net.Uri
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.ResolvingDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.audio.ForwardingAudioSink
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.SeekParameters
import androidx.media3.exoplayer.hls.playlist.HlsPlaylistTracker
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import dev.protoflix.core.api.AdaptAdvice
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Marker
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.Preferences
import dev.protoflix.core.api.probeLink
import dev.protoflix.core.api.ProgressReport
import dev.protoflix.core.api.ClientError
import dev.protoflix.core.api.SessionRequest
import dev.protoflix.core.api.SubtitleAddRequest
import dev.protoflix.core.api.SubtitleResult
import dev.protoflix.core.api.SubtitleSearch
import dev.protoflix.core.api.SubtitleSearchRequest
import dev.protoflix.core.api.Track
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.Version
import dev.protoflix.core.playback.Cue
import dev.protoflix.core.playback.DeviceCaps
import dev.protoflix.core.playback.NextUp
import dev.protoflix.core.playback.parseVtt
import dev.protoflix.core.playback.pickTracks
import dev.protoflix.core.playback.sameLanguage
import dev.protoflix.tv.data.SharedHttp
import dev.protoflix.tv.data.Store
import dev.protoflix.core.playback.END_SLACK_MS
import dev.protoflix.core.playback.EndVerdict
import dev.protoflix.core.playback.endVerdict
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.time.Instant
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

/** The player's verdict on a list that stopped growing, wherever it hides it among the causes. */
@OptIn(UnstableApi::class)
internal fun isStuckPlaylist(error: Throwable): Boolean =
    generateSequence(error) { it.cause }.take(8).any { it is HlsPlaylistTracker.PlaylistStuckException }

private const val MAX_STUCK_RETRIES = 10
private const val STUCK_RETRY_MS = 600L

/**
 * One playback from request to close: the session with the server, and the player under it.
 * The server decides what is sent and says why; this class never re-decides, it only follows.
 */
private const val JUMP_SETTLES_MS = 5000L
private const val STALL_AT_END_MS = 6000L
private val LANGUAGE = Regex("^[a-z]{2}(-[a-z]{2})?$")

/**
 * What the link really carries: bytes read over the time spent reading them. The player's own estimate only moves
 * at the end of a transfer, which a film sent whole never reaches, and its wait while the buffer is full is no
 * measure either: only the time inside a read counts.
 */
internal class LinkMeter {
    private val bytes = AtomicLong()
    private val nanos = AtomicLong()

    fun add(read: Int, took: Long) {
        bytes.addAndGet(read.toLong())
        nanos.addAndGet(took)
    }

    /** The rate since the last answer, once enough has passed to say; null until then. */
    fun take(): Long? {
        if (bytes.get() < 1_048_576 || nanos.get() <= 0) return null
        val b = bytes.getAndSet(0)
        val n = nanos.getAndSet(0)
        return if (n > 0) (b * 8.0 * 1e9 / n).toLong() else null
    }
}

/**
 * The player's buffering, with one rule of the web's (adaptive.ts, startBufferMs): a stream that takes more than three
 * quarters of the link holds its start until 4 s are buffered, 6 s at most, instead of starting on one segment and
 * stopping 2 s later (seen at 3 Mb/s, 2026-11-27). Everything else is Media3's.
 */
@OptIn(UnstableApi::class)
private class StartHold(private val inner: androidx.media3.exoplayer.LoadControl) : androidx.media3.exoplayer.LoadControl {
    /** Until when a start is held (wall clock, ms); 0: not held. */
    @Volatile var until = 0L

    override fun shouldStartPlayback(p: androidx.media3.exoplayer.LoadControl.Parameters): Boolean {
        if (until > 0 && !p.rebuffering && System.currentTimeMillis() < until && p.bufferedDurationUs < 4_000_000) return false
        return inner.shouldStartPlayback(p)
    }

    override fun onPrepared(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.onPrepared(playerId)
    override fun onTracksSelected(p: androidx.media3.exoplayer.LoadControl.Parameters, groups: androidx.media3.exoplayer.source.TrackGroupArray, selections: Array<out androidx.media3.exoplayer.trackselection.ExoTrackSelection?>) =
        inner.onTracksSelected(p, groups, selections)
    override fun onStopped(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.onStopped(playerId)
    override fun onReleased(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.onReleased(playerId)
    override fun getAllocator(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.getAllocator(playerId)
    override fun getBackBufferDurationUs(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.getBackBufferDurationUs(playerId)
    override fun retainBackBufferFromKeyframe(playerId: androidx.media3.exoplayer.analytics.PlayerId) = inner.retainBackBufferFromKeyframe(playerId)
    override fun shouldContinueLoading(p: androidx.media3.exoplayer.LoadControl.Parameters) = inner.shouldContinueLoading(p)
    override fun shouldContinuePreloading(playerId: androidx.media3.exoplayer.analytics.PlayerId, timeline: androidx.media3.common.Timeline, id: androidx.media3.exoplayer.source.MediaSource.MediaPeriodId, bufferedDurationUs: Long) =
        inner.shouldContinuePreloading(playerId, timeline, id, bufferedDurationUs)
}

@OptIn(UnstableApi::class)
private class MeteredSource(private val upstream: DataSource, private val meter: LinkMeter) : DataSource by upstream {
    override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
        val start = System.nanoTime()
        val n = upstream.read(buffer, offset, length)
        if (n > 0) meter.add(n, System.nanoTime() - start)
        return n
    }
}

@OptIn(UnstableApi::class)





/**
 * The player's clock runs on the sound: told the sound is `delay` behind where it is, the player shows each picture that
 * much later. A sound bar on the TV's line output adds a delay the TV does not report; this answers it, decoded or passed through.
 */
@UnstableApi
private class DelayedAudioSink(sink: AudioSink, private val delay: () -> Long) : ForwardingAudioSink(sink) {
    override fun getCurrentPositionUs(sourceEnded: Boolean): Long {
        val p = super.getCurrentPositionUs(sourceEnded)
        return if (p == AudioSink.CURRENT_POSITION_NOT_SET) p else p - delay()
    }
}

class PlaybackController(
    private val context: Context,
    private val api: Api,
    private val store: Store,
    private val scope: CoroutineScope,
) {
    sealed interface Phase {
        data object Loading : Phase
        data object Playing : Phase
        data class Failed(val error: Throwable) : Phase
        data object Ended : Phase
    }

    private val caps = DeviceCaps.detect(context)

    /** This set shows Dolby Vision itself; otherwise it shows the file's HDR10 base. */
    val showsDolbyVision get() = "dolby_vision" in caps.hdrDisplay
    private val failedCodecs = HashSet<String>()

    /** Where the current token goes: a renewal swaps it in the addresses of the next requests, with no hiccup. */
    private val token = AtomicReference<String?>(null)

    private val selector = androidx.media3.exoplayer.trackselection.DefaultTrackSelector(context).apply {
        // Tunnelled where the TV can: its own pipeline then times the picture on the sound it really plays. Measured on the
        // reference TV (flash and beep filmed by a phone, 2026-11-10): the sound came 53 to 64 ms closer to its picture.
        setParameters(buildUponParameters().setTunnelingEnabled(true))
    }

    private lateinit var hold: StartHold
    val player: ExoPlayer = buildPlayer()

    var phase by mutableStateOf<Phase>(Phase.Loading)
        private set
    var session by mutableStateOf<PlaybackSession?>(null)
        private set
    var detail by mutableStateOf<Detail?>(null)
        private set
    var version by mutableStateOf<Version?>(null)
        private set
    var audioTrack by mutableStateOf<Track?>(null)
        private set
    var subtitleTrack by mutableStateOf<Track?>(null)
        private set
    var quality by mutableStateOf(store.quality)
        private set
    /** The picture's wait for the sound (Store.audioDelayMs), read by the audio sink on the playback thread. */
    var audioDelayMs by mutableStateOf(store.audioDelayMs)
        private set
    /** Where a film picked up again began, for the few seconds the player offers to start over; null otherwise. */
    var resumedFrom by mutableStateOf<Long?>(null)
        private set
    @Volatile private var audioDelayUs = store.audioDelayMs * 1000L
    var cues by mutableStateOf<List<Cue>>(emptyList())
        private set
    /** Picture subtitles (PGS, DVB, DVD) the player reads from the file itself, when the server left them in it. */
    var pictureCues by mutableStateOf<List<androidx.media3.common.text.Cue>>(emptyList())
        private set
    var isPlaying by mutableStateOf(false)
        private set
    var buffering by mutableStateOf(true)
        private set
    /** The session the server said the player waits for: its processor does not keep up with the conversion. */
    var serverBehind by mutableStateOf<String?>(null)
        private set

    /**
     * The server does not keep up with this session: it said so before the start (its forecast) or during it (the
     * player waited for the conversion). A wait then gets its reason on screen.
     */
    val serverSlow: Boolean
        get() = session.let { s -> s != null && (serverBehind == s.id || s.reasons.any { it.code == "server_too_slow" }) }
    /** The film's first picture has been on the surface: the opening is over, whatever a later stall does. */
    var pictured by mutableStateOf(false)
        private set
    /** Whether this media has played once: the opening curtain waits for it, not for the first picture alone. */
    var started by mutableStateOf(false)
        private set
    private var keyframeStart = false
    /** A start waiting to be ready, to be placed on its keyframe before it plays. */
    private var keyframeSeek = false
    /** When the current media was handed to the player: the start of the no-picture watch. */
    private var attachedAt = 0L
    /** The film's position, twice a second: read only by the small parts of the screen that show it. */
    var position by mutableLongStateOf(0L)
        private set
    var marker by mutableStateOf<Marker?>(null)
        private set
    var nextEpisode by mutableStateOf<Item?>(null)
        private set
    var episodes by mutableStateOf<List<Item>>(emptyList())
        private set
    /** An episode's series and season: the logo and the numbers belong to them, not to the episode. */
    var series by mutableStateOf<Detail?>(null)
        private set
    var season by mutableStateOf<Item?>(null)
        private set
    private var seasons by mutableStateOf<Map<String, Item>>(emptyMap())
    val logo get() = series?.logo ?: detail?.logo

    /** The automatic quality's limit, in force for every session opened from now on. */
    private var rateLimit = 0L
    private val link = LinkMeter()
    private var measuredBps = 0L
    private var lastJump = 0L

    val duration: Long get() = session?.duration_ms?.takeIf { it > 0 } ?: detail?.duration_ms ?: 0

    private val closer = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    /** The last error told to the server, which the session's close waits for. */
    @Volatile private var errorSent: Job? = null
    private var seq = 0L
    private var preferences = Preferences()
    private var startedAt = System.currentTimeMillis()
    private var subtitleJob: Job? = null
    private var currentItem: String? = null
    private var currentParent: String? = null
    private var suspendedAt: Long? = null

    // One exchange with the server at a time: a held key must not become a burst of sessions, each with its conversion.
    private val opening = Mutex()
    private var switchJob: Job? = null
    private var seekJob: Job? = null
    /** Where a seek still on its way to the server is going: the next press counts from there. */
    private var seekTarget: Long? = null

    init {
        player.addListener(object : Player.Listener {
            override fun onIsPlayingChanged(playing: Boolean) {
                if (playing) {
                    started = true
                    hold.until = 0
                }
                if (playing && keyframeStart) {
                    keyframeStart = false
                    player.setSeekParameters(SeekParameters.CLOSEST_SYNC)
                }
                isPlaying = playing
                report(if (playing) "playing" else if (waitingForData()) "buffering" else "paused")
            }

            override fun onPositionDiscontinuity(oldPosition: Player.PositionInfo, newPosition: Player.PositionInfo, reason: Int) {
                if (reason == Player.DISCONTINUITY_REASON_SEEK) lastJump = System.currentTimeMillis()
            }

            override fun onPlaybackStateChanged(state: Int) {
                buffering = state == Player.STATE_BUFFERING || state == Player.STATE_IDLE
                if (state == Player.STATE_READY && keyframeSeek) {
                    keyframeSeek = false
                    if (player.currentPosition > 1_000) player.seekTo(player.currentPosition)
                    player.playWhenReady = true
                }
                if (state == Player.STATE_ENDED) reachedEnd()
            }

            override fun onTracksChanged(tracks: Tracks) {
                selectAudioInFile(tracks)
                selectSubtitleInFile(tracks)
            }

            override fun onCues(cueGroup: CueGroup) {
                pictureCues = cueGroup.cues.filter { it.bitmap != null }
            }

            override fun onRenderedFirstFrame() {
                pictured = true
            }

            override fun onPlayerError(error: PlaybackException) {
                val decoder = error.errorCode in PlaybackException.ERROR_CODE_DECODER_INIT_FAILED..PlaybackException.ERROR_CODE_DECODING_RESOURCES_RECLAIMED
                val audioOutput = error.errorCode in PlaybackException.ERROR_CODE_AUDIO_TRACK_INIT_FAILED..PlaybackException.ERROR_CODE_AUDIO_TRACK_OFFLOAD_INIT_FAILED
                val ofAudio = audioOutput || MimeTypes.isAudio((error as? androidx.media3.exoplayer.ExoPlaybackException)?.rendererFormat?.sampleMimeType)
                val video = version?.video?.firstOrNull()
                val audio = audioTrack?.codec
                val s = session
                val what = "${error.errorCodeName}: ${error.cause?.message ?: error.message}".take(200)
                val audioFault = (decoder || audioOutput) && ofAudio && audio != null && s?.mode != "transcode"
                if (audioFault && retryAudioHere(error, decoder, "$audio: $what")) {
                    // Tried again here, in stereo or with FFmpeg's decoder: the server is not needed for it.
                } else if (audioFault && failedCodecs.add(audio!!)) {
                    // A sound this set could play neither as it is, nor in stereo, nor with FFmpeg: the server converts it.
                    reportError("audio_failed", "$audio: $what")
                    ffmpegAudio = null
                    switchSession(position)
                } else if (decoder && video?.codec != null && s?.mode != "transcode" && failedCodecs.add(video.codec!!)) {
                    // A decoder that claimed this picture and could not: ask the server for another, once, at the same place.
                    // A remux copies the picture too (a 4K HDR film on a set that claimed it, 2026-11-20).
                    reportError("decoder_failed", "${video.codec} ${video.profile.orEmpty()} ${video.width}x${video.height}: $what")
                    switchSession(position)
                } else if (error.errorCode == PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS || error.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED) {
                    switchSession(position)
                } else if (isStuckPlaylist(error) && stuckRetries < MAX_STUCK_RETRIES) {
                    // A conversion just started can look stuck to the player for a moment: read its list again.
                    stuckRetries++
                    scope.launch {
                        delay(STUCK_RETRY_MS)
                        player.prepare()
                    }
                } else {
                    reportError("player_error", what)
                    phase = Phase.Failed(error)
                }
            }
        })

        scope.launch {
            var lastHeartbeat = 0L
            while (true) {
                delay(500)
                val p = filmPosition()
                position = seekTarget ?: p
                marker = version?.markers?.firstOrNull { p >= it.start_ms && p < it.end_ms - 1000 }
                val intro = marker
                if (intro != null && intro.kind == "intro" && store.skipIntro && isPlaying) seekTo(intro.end_ms)
                val now = System.currentTimeMillis()
                noPictureWatch(now)
                stallAtEndWatch(now)
                val waiting = waitingForData()
                if ((isPlaying || waiting) && now - lastHeartbeat > 10_000) {
                    lastHeartbeat = now
                    report(if (waiting) "buffering" else "playing")
                }
            }
        }
    }

    private fun buildPlayer(): ExoPlayer {
        val http = OkHttpDataSource.Factory(SharedHttp)
        val metered = DataSource.Factory { MeteredSource(http.createDataSource(), link) }
        val resolving = ResolvingDataSource.Factory(metered) { spec ->
            val current = token.get()
            val uri = spec.uri.toString()
            val m = TOKEN_PATH.find(uri)
            if (current != null && m != null) spec.withUri(Uri.parse(uri.replaceRange(m.groups[1]!!.range, current))) else spec
        }
        // The buffer is counted in bytes as well as seconds, the bytes from the heap Android gives the app (MemoryBudget).
        val load = StartHold(DefaultLoadControl.Builder()
            .setBufferDurationsMs(20_000, 50_000, 1_500, 3_000)
            .setTargetBufferBytes(dev.protoflix.core.playback.MemoryBudget.playerBufferBytes(context))
            .setPrioritizeTimeOverSizeThresholds(false)
            .build()).also { hold = it }
        val renderers = object : DefaultRenderersFactory(context) {
            // FFmpeg reads the sound only in its isolated process, after the set's decoders (audit V1, zone 12): Media3's
            // own FFmpeg renderer, which decodes in the app beside its token, is left out.
            override fun buildAudioRenderers(
                context: Context, extensionRendererMode: Int, mediaCodecSelector: androidx.media3.exoplayer.mediacodec.MediaCodecSelector,
                enableDecoderFallback: Boolean, audioSink: AudioSink, eventHandler: android.os.Handler,
                eventListener: androidx.media3.exoplayer.audio.AudioRendererEventListener, out: ArrayList<androidx.media3.exoplayer.Renderer>,
            ) {
                super.buildAudioRenderers(context, EXTENSION_RENDERER_MODE_OFF, mediaCodecSelector, enableDecoderFallback, audioSink, eventHandler, eventListener, out)
                out += androidx.media3.decoder.ffmpeg.IsolatedFfmpegAudioRenderer(context, eventHandler, eventListener, audioSink)
            }

            // The TV never takes FFmpeg's video decoder: the server converts what the set cannot decode.
            override fun buildVideoRenderers(
                context: Context, extensionRendererMode: Int, mediaCodecSelector: androidx.media3.exoplayer.mediacodec.MediaCodecSelector,
                enableDecoderFallback: Boolean, eventHandler: android.os.Handler,
                eventListener: androidx.media3.exoplayer.video.VideoRendererEventListener, allowedVideoJoiningTimeMs: Long,
                out: ArrayList<androidx.media3.exoplayer.Renderer>,
            ) = super.buildVideoRenderers(context, EXTENSION_RENDERER_MODE_OFF, mediaCodecSelector, enableDecoderFallback, eventHandler, eventListener, allowedVideoJoiningTimeMs, out)

            override fun buildAudioSink(context: Context, enableFloatOutput: Boolean, enableAudioTrackPlaybackParams: Boolean): AudioSink {
                val sink = DefaultAudioSink.Builder(context)
                    .setEnableFloatOutput(enableFloatOutput)
                    .setEnableAudioTrackPlaybackParams(enableAudioTrackPlaybackParams)
                    // Stereo only once a set refused more channels (retryAudioHere): idle otherwise.
                    .setAudioProcessors(arrayOf(StereoDownmix()))
                    .build()
                return DelayedAudioSink(sink) { audioDelayUs }
            }
        }
            .setMediaCodecSelector { mime, secure, tunneling ->
                if (mime == ffmpegAudio) emptyList() else androidx.media3.exoplayer.mediacodec.MediaCodecSelector.DEFAULT.getDecoderInfos(mime, secure, tunneling)
            }
            .setEnableDecoderFallback(true)
            .setEnableAudioTrackPlaybackParams(false)
            // Decoders the app carries (ADR 0042) only where the TV has none.
            .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
        return ExoPlayer.Builder(context, renderers)
            .setTrackSelector(selector)
            .setMediaSourceFactory(DefaultMediaSourceFactory(resolving))
            .setLoadControl(load)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setSeekBackIncrementMs(10_000)
            .setSeekForwardIncrementMs(10_000)
            .build()
            // Subtitles are read and drawn by this app: the player has no reason to decode the file's own.
            .also { it.trackSelectionParameters = it.trackSelectionParameters.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build() }
    }

    /** A file sent as it is holds every audio track: the chosen one is picked here, whatever the set's language would prefer. */
    private fun selectAudioInFile(tracks: Tracks) {
        if (session?.mode != "direct_play") return
        val wanted = audioTrack ?: return
        val listed = version?.audio.orEmpty()
        val groups = tracks.groups.filter { it.type == C.TRACK_TYPE_AUDIO }
        val group = groups.takeIf { it.size == listed.size }?.getOrNull(listed.indexOfFirst { it.id == wanted.id })
            ?: groups.firstOrNull { sameLanguage(it.getTrackFormat(0).language, wanted.language) }
            ?: return
        if (group.isSelected) return
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
            .build()
    }

    /**
     * A picture subtitle the server left in the file sent as it is: the player decodes it and this app draws it.
     * Any other case keeps the player's own subtitles off, as the app reads and draws text ones itself.
     */
    private fun selectSubtitleInFile(tracks: Tracks) {
        val params = player.trackSelectionParameters
        val inFile = session?.mode == "direct_play" && session?.selected?.subtitle_delivery == "in_stream"
        val wanted = subtitleTrack
        if (!inFile || wanted == null) {
            if (C.TRACK_TYPE_TEXT !in params.disabledTrackTypes) {
                player.trackSelectionParameters = params.buildUpon().clearOverridesOfType(C.TRACK_TYPE_TEXT).setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
            }
            pictureCues = emptyList()
            return
        }
        // The file's own subtitle tracks, in its order: the player lists them the same way.
        val listed = version?.subtitles.orEmpty().filter { !it.external && !it.saved }
        val groups = tracks.groups.filter { it.type == C.TRACK_TYPE_TEXT }
        val group = groups.takeIf { it.size == listed.size }?.getOrNull(listed.indexOfFirst { it.id == wanted.id })
            ?: groups.firstOrNull { g -> g.getTrackFormat(0).let { isPicture(it.sampleMimeType) || isPicture(it.codecs) } && sameLanguage(g.getTrackFormat(0).language, wanted.language) }
            ?: return
        if (group.isSelected && C.TRACK_TYPE_TEXT !in params.disabledTrackTypes) return
        player.trackSelectionParameters = params.buildUpon()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false)
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
            .build()
    }

    /** Steps of 25 ms, from the sound ahead by 300 ms to the sound late by 500 ms. */
    fun setAudioDelay(ms: Int) {
        val v = ms.coerceIn(-300, 500)
        audioDelayMs = v
        audioDelayUs = v * 1000L
        store.audioDelayMs = v
    }

    private fun isPicture(mime: String?): Boolean = mime == MimeTypes.APPLICATION_PGS || mime == MimeTypes.APPLICATION_DVBSUBS || mime == MimeTypes.APPLICATION_VOBSUB

    /** Film time: an HLS output starts at the session's offset, a direct file at zero. */
    private var stuckRetries = 0

    fun filmPosition(): Long = (session?.timeline_offset_ms ?: 0L) + player.currentPosition.coerceAtLeast(0)

    /** The player's own clock, the one subtitle cues are written on. */
    fun playerClock(): Long = player.currentPosition.coerceAtLeast(0)

    fun start(itemId: String, parentId: String?, fromStart: Boolean, atMs: Long? = null) {
        currentItem = itemId
        currentParent = parentId
        // A quality chosen in the player holds for the episodes chained after it, as on the web.
        quality = Sitting.quality ?: store.quality
        // FFmpeg took one film's sound: the next goes to the set's decoders again.
        ffmpegAudio = null
        phase = Phase.Loading
        startedAt = System.currentTimeMillis()
        scope.launch {
            try {
                val d = patiently { api.detail(itemId) }
                detail = d
                // Beside the opening, not after it: the curtain says what is opening while the stream gets ready.
                if (parentId != null) {
                    launch { runCatching { series = api.detail(parentId) } }
                    launch { loadSiblings(itemId, parentId) }
                }
                val v = d.version
                version = v
                preferences = runCatching { api.preferences() }.getOrDefault(Preferences())
                val first = pickTracks(v?.audio.orEmpty(), v?.subtitles.orEmpty(), Sitting.over(preferences))
                audioTrack = first.audio
                subtitleTrack = first.subtitle
                val from = atMs ?: if (fromStart) 0L else d.progress?.takeIf { !it.completed }?.position_ms ?: 0L
                resumedFrom = from.takeIf { atMs == null && !fromStart && it > 60_000 }
                opening.withLock { open(from) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                phase = Phase.Failed(e)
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

    /**
     * The link's speed from the server's test file, kept ten minutes like the web's; [fresh] false only reads what
     * was kept, so a stream already playing is not raced by a probe. Null when never measured or nothing came.
     */
    private suspend fun probed(fresh: Boolean): Long? {
        val now = System.currentTimeMillis()
        probe?.let { (bps, at) -> if (now - at < 10 * 60_000) return bps }
        if (!fresh) return null
        val bps = api.probeLink() ?: return null
        probe = bps to now
        if (lastLinkBps == 0L) lastLinkBps = bps
        return bps
    }

    private suspend fun open(fromMs: Long) {
        val v = version
        // A bitmap track must be burnt in by the server; a text track is drawn here and needs nothing from it.
        val burn = subtitleTrack?.takeIf { it.subtitle_format == "bitmap" }
        val previous = session
        // The next episode, prepared during the last one's credits (NextUp): taken as it is, already converting.
        val prepared = if (previous == null) {
            NextUp.take(NextUp.Wish(detail?.id ?: currentItem!!, v?.id, audioTrack?.id, burn?.id, quality, fromMs))
                ?.also { if (NextUp.carriedLimit > 0) rateLimit = NextUp.carriedLimit }
        } else null
        // « Auto » with nothing learnt yet: the link measured first, as the web does, so a film the link cannot carry
        // is converted from the start rather than stopped seconds in (seen at 3 Mb/s, 2026-11-27).
        val link = if (prepared == null && quality == "auto" && rateLimit == 0L) probed(fresh = previous == null) else null
        // Once asked, the answer is awaited even by a change of mind: a session the server made must be used or closed.
        val s = prepared ?: withContext(NonCancellable) {
            patiently {
                api.startSession(
                    SessionRequest(
                        item_id = detail?.id ?: currentItem!!,
                        version_id = v?.id,
                        start_position_ms = fromMs,
                        audio_track_id = audioTrack?.id,
                        subtitle_track_id = burn?.id,
                        quality = quality,
                        capabilities = tvCapabilities(caps, failedCodecs).let {
                            when {
                                rateLimit > 0 -> it.copy(max_bitrate_bps = rateLimit)
                                link != null -> it.copy(max_bitrate_bps = link)
                                else -> it
                            }
                        },
                    ),
                )
            }
        }
        if (!currentCoroutineContext().isActive) {
            closeSession(s.id, null)
            return
        }
        attach(s, fromMs)
        // The old session stays until the new one is accepted.
        if (previous != null && previous.id != s.id) closeSession(previous.id, null)
    }

    /**
     * Opens the next episode's session now, as its player will open it (from its start, same quality, its tracks by
     * the account's preferences), beside the one playing: the server converts it during the countdown (NextUp, as on
     * the web and the phone).
     */
    fun prepareNext() {
        val next = nextEpisode ?: return
        val follows = session?.id
        val limit = rateLimit
        val q = quality
        val prefs = Sitting.over(preferences)
        // The link as the episode in course was opened under it: the probe's, while kept.
        val link = probe?.takeIf { q == "auto" && System.currentTimeMillis() - it.second < 10 * 60_000 }?.first
        val declared = tvCapabilities(caps, failedCodecs).let {
            when {
                limit > 0 -> it.copy(max_bitrate_bps = limit)
                link != null -> it.copy(max_bitrate_bps = link)
                else -> it
            }
        }
        // No first seconds in memory: this player does not read them (core Media3Player does), and the TV is short of RAM.
        NextUp.prepare(api, next.id, limit, prefetch = false) {
            val d = api.detail(next.id)
            val v = d.version
            val t = pickTracks(v?.audio.orEmpty(), v?.subtitles.orEmpty(), prefs)
            val burn = t.subtitle?.takeIf { it.subtitle_format == "bitmap" }
            SessionRequest(next.id, v?.id, 0L, t.audio?.id, burn?.id, q, declared, follows = follows) to
                NextUp.Wish(next.id, v?.id, t.audio?.id, burn?.id, q, 0L)
        }
    }

    /** The countdown refused, or the player left elsewhere: what was prepared is closed. */
    fun dropNext() = NextUp.drop(nextEpisode?.id)

    private fun attach(s: PlaybackSession, fromMs: Long) {
        session = s
        // A tight link: the stream takes more than three quarters of what was last measured (here or the episode before).
        val stream = s.output?.bitrate_bps ?: 0L
        val linkBps = measuredBps.takeIf { it > 0 } ?: lastLinkBps
        hold.until = if (stream > 0 && linkBps > 0 && stream > 0.75 * linkBps) System.currentTimeMillis() + 6_000 else 0
        lastJump = System.currentTimeMillis()
        seq = 0
        seekTarget = null
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon().clearOverridesOfType(C.TRACK_TYPE_AUDIO).build()
        token.set(TOKEN_PATH.find(s.delivery.url)?.groupValues?.get(1))
        val hls = s.delivery.protocol.startsWith("hls")
        val builder = MediaItem.Builder().setUri(api.absolute(s.delivery.url))
        if (hls) {
            builder.setMimeType(MimeTypes.APPLICATION_M3U8)
            // The server's playlist grows as it converts: never let the player treat it as a broadcast to catch up with.
            builder.setLiveConfiguration(MediaItem.LiveConfiguration.Builder().setMinPlaybackSpeed(1f).setMaxPlaybackSpeed(1f).build())
        }
        stuckRetries = 0
        // Tunnelled, the TV shows every picture from the keyframe before the start at full speed, the "acceleration"
        // seen after a cast (2026-11-10): the start lands on that keyframe instead, a few seconds early, which also
        // helps pick the story up again. Once playing, seeks go to the nearest keyframe.
        player.setSeekParameters(SeekParameters.PREVIOUS_SYNC)
        keyframeStart = true
        attachedAt = System.currentTimeMillis()
        player.setMediaItem(builder.build(), (fromMs - s.timeline_offset_ms).coerceAtLeast(0))
        player.prepare()
        // Ready first, in pause under the curtain, then placed again on the keyframe and only then played: the
        // seek parameters are not applied to the first position (seen on the TV, 2026-11-11), a seek once ready is.
        player.playWhenReady = false
        keyframeSeek = true
        phase = Phase.Playing
        loadSubtitles()
        scheduleRenewal(s)
    }

    private fun scheduleRenewal(s: PlaybackSession) {
        val wait = s.renew_after_ms ?: return
        scope.launch {
            delay(wait)
            if (session?.id != s.id) return@launch
            runCatching { api.session(s.id) }.onSuccess { renewed ->
                if (session?.id == s.id) {
                    TOKEN_PATH.find(renewed.delivery.url)?.groupValues?.get(1)?.let(token::set)
                    scheduleRenewal(renewed)
                }
            }.onFailure { e ->
                // Ended by the server at renewal, as for a session opened at home and renewed from outside above the
                // account's remote cap (audit V1, 11.1): a new one at the same place, which gets the cap.
                if (e is ApiError && e.code == "session_ended" && session?.id == s.id) switchSession(filmPosition())
            }
        }
    }

    /** From the top, after the end: the same session, the file or its finished conversion. */
    fun replay() {
        phase = Phase.Playing
        seekTo(0)
        player.play()
    }

    /** The season an episode of this series belongs to, once the episodes are known. */
    fun seasonOf(itemId: String): Item? = seasons[itemId]

    fun togglePause() {
        if (player.isPlaying) player.pause() else player.play()
    }

    /** A jump counted from where the film is going, not where it still is. */
    fun seekBy(deltaMs: Long) = seekTo((seekTarget ?: filmPosition()) + deltaMs)

    /** From the very beginning, as from the title page's button. */
    fun startOver() {
        resumedFrom = null
        seekTo(0)
    }

    fun dismissResume() {
        resumedFrom = null
    }

    fun seekTo(targetMs: Long) {
        resumedFrom = null
        val s = session ?: return
        val target = targetMs.coerceIn(0, duration.takeIf { it > 0 } ?: Long.MAX_VALUE)
        position = target
        seekJob?.cancel()
        seekTarget = null
        if (s.mode == "direct_play" || s.output_complete) {
            player.seekTo((target - s.timeline_offset_ms).coerceAtLeast(0))
            return
        }
        val relative = target - s.timeline_offset_ms
        val produced = player.duration.takeIf { it != C.TIME_UNSET } ?: 0L
        if (relative in 0..produced) {
            player.seekTo(relative)
        } else {
            // Beyond what has been converted: the server restarts there and gives a new playlist.
            // Only once the remote rests: each restart costs the server a conversion.
            buffering = true
            seekTarget = target
            seekJob = scope.launch {
                delay(SEEK_REST_MS)
                opening.withLock {
                    val current = session ?: return@withLock
                    try {
                        val moved = withContext(NonCancellable) { api.seekSession(current.id, target) }
                        currentCoroutineContext().ensureActive()
                        attach(moved, target)
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        reopen(target)
                    }
                }
            }
        }
    }

    /** A new session at the same place: audio, burnt-in subtitles or quality changed, or the old one was lost. */
    /**
     * A set that takes the file, fills its buffer and never shows a picture, without an error: some decoders claim a
     * picture they cannot draw (a 4K HDR film on a Xiaomi TV, 2026-11-20). After 12 s with seconds of the film in hand
     * and no picture, the picture is asked of the server instead, once per codec.
     */
    private fun noPictureWatch(now: Long) {
        val s = session ?: return
        val codec = version?.video?.firstOrNull()?.codec ?: return
        if (pictured || phase !is Phase.Playing || s.mode == "transcode" || attachedAt == 0L) return
        if (now - attachedAt < 12_000 || player.totalBufferedDuration < 3_000) return
        if (!failedCodecs.add(codec)) return
        val v = version?.video?.firstOrNull()
        reportError("no_picture", "$codec ${v?.profile.orEmpty()} ${v?.width}x${v?.height}: ${player.totalBufferedDuration} ms buffered, no picture after 12 s")
        switchSession(position)
    }

    /**
     * A sound the set claimed and failed to play, tried again here before the server converts it (2026-11-24): first
     * brought down to stereo (a set that claims 5.1 and refuses six channels), then decoded by FFmpeg, which the app
     * carries, in place of the set's own decoder. Each step is told to the server, which keeps it for the administrator.
     */
    private fun retryAudioHere(error: PlaybackException, decoder: Boolean, what: String): Boolean {
        val exo = error as? androidx.media3.exoplayer.ExoPlaybackException
        val format = exo?.rendererFormat?.takeIf { MimeTypes.isAudio(it.sampleMimeType) } ?: player.audioFormat
        val mime = format?.sampleMimeType ?: return false
        val step = audioRetryStep(
            channels = format.channelCount,
            stereoOn = StereoDownmix.on,
            ffmpegTried = ffmpegAudio != null,
            ffmpegDecodes = ffmpegDecodes(mime),
            ffmpegDecoderFailed = decoder && exo?.rendererName == ISOLATED_FFMPEG,
        ) ?: return false
        when (step) {
            "stereo" -> StereoDownmix.on = true
            "ffmpeg" -> ffmpegAudio = mime
        }
        reportError("audio_failed", "$what; tried again here: $step")
        player.seekTo(player.currentPosition)
        player.prepare()
        return true
    }

    /** Whether the app's FFmpeg reads this sound (its library loaded, the decoder built in: apps/ffmpeg-audio/build.sh). */
    private fun ffmpegDecodes(mime: String): Boolean = runCatching {
        androidx.media3.decoder.ffmpeg.FfmpegLibrary.isAvailable() && androidx.media3.decoder.ffmpeg.FfmpegLibrary.supportsFormat(mime)
    }.getOrDefault(false)

    /**
     * The sound format FFmpeg's decoder takes: the set's decoders are hidden from the player for it, so the track goes
     * to FFmpeg at the next prepare. Disabling the set's audio renderer instead left the film silent: the track stayed
     * mapped to it (tried 2026-11-24).
     */
    @Volatile private var ffmpegAudio: String? = null

    /** Said once to the server, beside the heartbeats; an older server refuses the field, and that is fine. */
    private fun reportError(code: String, detail: String) {
        val s = session ?: return
        seq++
        val report = ProgressReport(filmPosition(), if (isPlaying) "playing" else "buffering", seq, Instant.now().toString(), error = ClientError(code, detail.take(200)))
        errorSent = closer.launch { runCatching { api.reportProgress(s.id, report) } }
    }

    private fun switchSession(atMs: Long) {
        seekJob?.cancel()
        seekTarget = null
        switchJob?.cancel()
        switchJob = scope.launch { opening.withLock { reopen(atMs) } }
    }

    private suspend fun reopen(atMs: Long) {
        try {
            buffering = true
            open(atMs)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            phase = Phase.Failed(e)
        }
    }

    fun chooseAudio(track: Track) {
        if (track.id == audioTrack?.id) return
        Sitting.choseAudio(track.language)
        audioTrack = track
        switchSession(filmPosition())
    }

    fun chooseSubtitle(track: Track?) {
        Sitting.choseSubtitle(track?.language)
        val wasBurnt = subtitleTrack?.subtitle_format == "bitmap"
        subtitleTrack = track
        if (wasBurnt || track?.subtitle_format == "bitmap") {
            switchSession(filmPosition())
        } else loadSubtitles()
    }

    /** The languages to look for online: the account's subtitle languages, else the interface's. */
    fun subtitleLanguages(fallback: String): List<String> =
        preferences.subtitle_languages.map { it.lowercase() }.filter { LANGUAGE.matches(it) }.ifEmpty { listOf(fallback) }.distinct().take(5)

    suspend fun searchSubtitles(languages: List<String>): SubtitleSearch {
        val d = detail ?: throw IllegalStateException("no title")
        return api.searchSubtitles(d.id, SubtitleSearchRequest(version?.id, languages))
    }

    /** Fetched and kept by the server, then shown at once: a new session lists its file. */
    suspend fun addSubtitle(r: SubtitleResult) {
        val d = detail ?: return
        val track = api.addSubtitle(d.id, SubtitleAddRequest(version?.id, r.id, r.language, r.hearing_impaired))
        version = version?.let { v -> v.copy(subtitles = v.subtitles.filterNot { it.id == track.id } + track) }
        subtitleTrack = track
        switchSession(filmPosition())
    }

    fun chooseQuality(value: String) {
        if (value == quality) return
        quality = value
        Sitting.quality = value
        rateLimit = 0
        switchSession(filmPosition())
    }

    private fun loadSubtitles() {
        subtitleJob?.cancel()
        cues = emptyList()
        val track = subtitleTrack ?: return
        val url = session?.delivery?.subtitles?.firstOrNull { it.track_id == track.id }?.url ?: return
        subtitleJob = scope.launch {
            while (true) {
                val complete = try {
                    val (body, done) = api.subtitles(url)
                    cues = parseVtt(body)
                    done
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    false
                }
                if (complete) break
                // Still being extracted: asked again, the body then holds more lines.
                delay(4000)
            }
        }
    }

    private suspend fun loadSiblings(itemId: String, parentId: String) {
        // Without them no episode follows: asked again a few times rather than left empty after one failed request.
        repeat(3) { attempt ->
            if (loadSiblingsOnce(itemId, parentId)) return
            delay(2_000L * (attempt + 1))
        }
    }

    private suspend fun loadSiblingsOnce(itemId: String, parentId: String): Boolean =
        runCatching {
            val seasons = api.children(parentId).items
            val bySeason = HashMap<String, Item>()
            val all = seasons.flatMap { s ->
                if (s.kind == "season") api.children(s.id).items.also { list ->
                    list.forEach { bySeason[it.id] = s }
                    if (list.any { it.id == itemId }) season = s
                } else listOf(s)
            }
            this.seasons = bySeason
            episodes = all
            val i = all.indexOfFirst { it.id == itemId }
            nextEpisode = if (i >= 0) all.getOrNull(i + 1) else null
        }.onFailure { if (it is CancellationException) throw it }.isSuccess

    /**
     * The player has nothing more to play. A file sent as it is has really ended, unless it stopped long before its
     * end: then this set could not read it (an AVI of Lost ended after 0.1 s and the next episode came instead,
     * 2026-12-08), and the server converts it. A conversion's list also ends when it only ran out of what was made:
     * the server says whether the film was all converted, as on the phone. Until then the TV stayed on the last
     * picture and the next episode never came (2026-12-08 and 09).
     */
    private fun reachedEnd() {
        val s = session ?: return
        if (phase !is Phase.Playing) return
        when (endVerdict(s.mode, s.output_complete, filmPosition(), duration)) {
            EndVerdict.Ended -> ended()
            EndVerdict.Unreadable -> {
                val codec = version?.video?.firstOrNull()?.codec
                if (codec != null && failedCodecs.add(codec)) {
                    reportError("ended_early", "$codec: ended at ${filmPosition()} ms of $duration ms")
                    switchSession(filmPosition())
                } else phase = Phase.Failed(IllegalStateException("playback ended at ${filmPosition()} ms of $duration ms"))
            }
            EndVerdict.AskServer -> scope.launch {
                val done = try {
                    api.session(s.id).output_complete
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    false
                }
                if (session?.id != s.id || phase !is Phase.Playing) return@launch
                if (done || filmPosition() >= duration - END_SLACK_MS) ended() else switchSession(filmPosition())
            }
        }
    }

    private fun ended() {
        report("paused")
        phase = Phase.Ended
        // The episodes were not known yet: asked again, the card of the next one comes once they are.
        val item = currentItem
        val parent = currentParent
        if (nextEpisode == null && item != null && parent != null) scope.launch { loadSiblings(item, parent) }
    }

    private var stalledAtEndSince = 0L

    /** Held on its last picture without ever saying it ended, at the very end of the film: that is the end. */
    private fun stallAtEndWatch(now: Long) {
        val atEnd = phase is Phase.Playing && player.playWhenReady && !player.isPlaying && duration > 0 &&
            filmPosition() >= duration - END_SLACK_MS
        if (!atEnd) { stalledAtEndSince = 0L; return }
        if (stalledAtEndSince == 0L) { stalledAtEndSince = now; return }
        if (now - stalledAtEndSince >= STALL_AT_END_MS) { stalledAtEndSince = 0L; reachedEnd() }
    }

    /** Out of data while meant to play. Not after a jump: a seek always waits, and says nothing of the network. */
    private fun waitingForData(): Boolean =
        player.playWhenReady && player.playbackState == Player.STATE_BUFFERING && System.currentTimeMillis() - lastJump > JUMP_SETTLES_MS

    /** The server decides, this applies: a new session at the same place. A quality chosen by hand never gets here. */
    private fun adapt(sessionId: String, advice: AdaptAdvice) {
        if (session?.id != sessionId || quality != "auto" || phase !is Phase.Playing) return
        rateLimit = advice.max_bitrate_bps
        switchSession(filmPosition())
    }

    private fun report(state: String) {
        val s = session ?: return
        val at = filmPosition()
        seq++
        link.take()?.let { measuredBps = it; lastLinkBps = it }
        val report = ProgressReport(at, state, seq, Instant.now().toString(), measuredBps.takeIf { it > 0 }, player.totalBufferedDuration)
        closer.launch {
            try {
                val reply = api.reportProgress(s.id, report)
                if (reply?.server_behind == true) scope.launch { serverBehind = s.id }
                reply?.adapt?.let { advice -> scope.launch { adapt(s.id, advice) } }
            } catch (e: ApiError) {
                // A pause longer than the session's life: on the next press it restarts where it stood.
                if (e.code == "session_ended" && session?.id == s.id) scope.launch { switchSession(at) }
                // An administrator stopped it: the TV stops too, rather than open a new session by itself.
                if (e.code == "session_stopped" && session?.id == s.id) scope.launch {
                    seekJob?.cancel()
                    switchJob?.cancel()
                    player.pause()
                    session = null
                    phase = Phase.Failed(e)
                }
            } catch (_: Exception) {
            }
        }
    }

    private fun closeSession(id: String, finalReport: ProgressReport?) {
        closer.launch {
            // An error told after the session ended is lost: the server keeps it only while the session lives.
            errorSent?.join()
            finalReport?.let { runCatching { api.reportProgress(id, it) } }
            // A link that drops as the player closes would leave the session open five minutes, shown as playing:
            // the end is asked again a few times (seen 2026-11-27, two films "en cours" on one TV).
            for (wait in longArrayOf(2_000, 5_000, 15_000, 0)) {
                if (runCatching { api.endSession(id) }.isSuccess || wait == 0L) break
                kotlinx.coroutines.delay(wait)
            }
        }
    }

    /** Leaving the app: the conversion's slot must not wait five minutes to come free. */
    fun suspendPlayback() {
        val s = session ?: return
        val at = seekTarget ?: filmPosition()
        seekJob?.cancel()
        switchJob?.cancel()
        seekTarget = null
        suspendedAt = at
        player.pause()
        closeSession(s.id, ProgressReport(at, "paused", seq + 1, Instant.now().toString()))
        session = null
    }

    fun resumePlayback() {
        val at = suspendedAt ?: return
        suspendedAt = null
        switchSession(at)
    }

    fun release() {
        seekJob?.cancel()
        switchJob?.cancel()
        session?.let { s -> closeSession(s.id, ProgressReport(filmPosition(), "paused", seq + 1, Instant.now().toString())) }
        session = null
        player.release()
    }

    private companion object {
        /** The link's last measured rate in this run of the app: the next episode's player starts knowing it. */
        @Volatile var lastLinkBps = 0L
        /** The probe's last answer and when (wall clock, ms), for this run of the app. */
        @Volatile var probe: Pair<Long, Long>? = null
        val TOKEN_PATH = Regex("""/media/s/([^/]+)/""")
        const val SEEK_REST_MS = 350L
        /** The name FFmpeg's renderer gives itself (apps/ffmpeg-audio/isolated). */
        const val ISOLATED_FFMPEG = "IsolatedFfmpegAudioRenderer"
    }
}

/**
 * What to try here after the sound failed, before the server converts it: "stereo", "ffmpeg", or null for the server.
 * Once FFmpeg's own decoder failed (its isolated process did not start, or it could not read the track), neither
 * helps: the sink's stereo comes after the decoder, and FFmpeg is what failed. Each useless try cost the 5 s the app
 * waits for the isolated process: a DTS-HD film waited 3 tries, about 18 s, before the server converted it (2026-12-06).
 */
internal fun audioRetryStep(channels: Int, stereoOn: Boolean, ffmpegTried: Boolean, ffmpegDecodes: Boolean, ffmpegDecoderFailed: Boolean): String? = when {
    ffmpegDecoderFailed -> null
    !stereoOn && channels > 2 -> "stereo"
    !ffmpegTried && ffmpegDecodes -> "ffmpeg"
    else -> null
}
