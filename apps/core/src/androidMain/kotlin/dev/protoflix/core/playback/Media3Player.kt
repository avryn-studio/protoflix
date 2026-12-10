package dev.protoflix.core.playback

import android.content.Context
import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.ByteArrayDataSource
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.ResolvingDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.LoadControl
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.common.Timeline
import androidx.media3.exoplayer.trackselection.ExoTrackSelection
import androidx.media3.exoplayer.source.TrackGroupArray
import androidx.media3.exoplayer.analytics.PlayerId
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.trackselection.DefaultTrackSelector
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.audio.ForwardingAudioSink
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.SeekParameters
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.hls.playlist.HlsPlaylistTracker
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

/**
 * [MediaPlayer] over Media3, as the TV has played since its first version: HLS fMP4 and Matroska, audio chosen in the
 * file, a growing playlist never taken for a broadcast, the token swapped in the addresses of the next requests.
 * [bufferBytes] caps the buffer in bytes as well as seconds: two gigabytes of RAM is the TV's floor.
 */
/**
 * What a TV asks of the player beyond the phone's defaults. Every default is the phone's: nothing changes there.
 */
data class Media3Options(
    /**
     * Tunnelled where the set can: its own pipeline then times the picture on the sound it really plays. Measured on
     * the reference TV (flash and beep filmed by a phone, 2026-11-10): the sound came 53 to 64 ms closer to its picture.
     */
    val tunneling: Boolean = false,
    /** The app's own video decoders (ADR 0042); off on the TV: the server converts what the set cannot decode. */
    val videoExtensions: Boolean = true,
    /**
     * A start placed on the keyframe before it, ready in pause first then placed again and played: tunnelled, the TV
     * otherwise shows every picture from that keyframe at full speed (2026-11-10), and the seek parameters are not
     * applied to a first position (2026-11-11). Once playing, jumps go to the nearest keyframe.
     */
    val keyframeStart: Boolean = false,
    /** The sound's lag behind the picture, in µs, read on the playback thread (a sound bar's own delay); null: none. */
    val audioDelayUs: (() -> Long)? = null,
    /**
     * A sound the set claimed and failed to play is tried again here before the server converts it: in stereo, then
     * by FFmpeg ([MediaPlayer.retryAudioHere]). A failing audio output counts as the sound's failure too.
     */
    val localAudioRetry: Boolean = false,
    /** The step of the platform's own jumps (a remote's or a media session's), when set. */
    val seekIncrementMs: Long? = null,
)

@OptIn(UnstableApi::class)
class Media3Player(
    context: Context,
    http: OkHttpClient,
    bufferBytes: Int = 96 * 1024 * 1024,
    /** Where the phone keeps what its own decoder could not keep up with; null on the TV, which does not use it. */
    private val slow: SlowFormats? = null,
    private val options: Media3Options = Media3Options(),
) : MediaPlayer {
    private val token = AtomicReference<String?>(null)
    private val link = LinkMeter()
    private lateinit var hold: StartHold

    /** The platform player itself, for the surface the screen draws it on. */
    val exo: ExoPlayer

    override var listener: MediaPlayer.Listener? = null

    init {
        val upstream = OkHttpDataSource.Factory(http)
        val metered = DataSource.Factory { MeteredSource(upstream.createDataSource(), link) }
        val resolving = ResolvingDataSource.Factory(metered) { spec ->
            val current = token.get()
            val uri = spec.uri.toString()
            val m = TOKEN_PATH.find(uri)
            if (current != null && m != null) spec.withUri(Uri.parse(uri.replaceRange(m.groups[1]!!.range, current))) else spec
        }
        val load = StartHold(
            DefaultLoadControl.Builder()
                .setBufferDurationsMs(20_000, 50_000, 1_500, 3_000)
                .setTargetBufferBytes(bufferBytes)
                .setPrioritizeTimeOverSizeThresholds(false)
                .build(),
        ).also { hold = it }
        val sink: ((Context, Boolean, Boolean) -> AudioSink)? = if (!options.localAudioRetry && options.audioDelayUs == null) null else { ctx, float, params ->
            val built = DefaultAudioSink.Builder(ctx)
                .setEnableFloatOutput(float)
                .setEnableAudioTrackPlaybackParams(params)
                // Stereo only once a set refused more channels (retryAudioHere): idle otherwise.
                .apply { if (options.localAudioRetry) setAudioProcessors(arrayOf(StereoDownmix())) }
                .build()
            options.audioDelayUs?.let { DelayedAudioSink(built, it) } ?: built
        }
        val renderers = CarriedRenderers(context, options.videoExtensions, sink)
            // A sound handed to FFmpeg (retryAudioHere) is hidden from the set's decoders, so the track goes to it.
            .setMediaCodecSelector { mime, secure, tunneling ->
                if (mime == ffmpegAudio) emptyList() else MediaCodecSelector.DEFAULT.getDecoderInfos(mime, secure, tunneling)
            }
            .setEnableDecoderFallback(true)
            .setEnableAudioTrackPlaybackParams(false)
            // Decoders the app carries (ADR 0042) only where Android has none: hardware first.
            .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
        val builder = ExoPlayer.Builder(context, renderers)
        if (options.tunneling) builder.setTrackSelector(DefaultTrackSelector(context).apply { setParameters(buildUponParameters().setTunnelingEnabled(true)) })
        options.seekIncrementMs?.let { builder.setSeekBackIncrementMs(it).setSeekForwardIncrementMs(it) }
        exo = builder
            // A file kept on the device (offline copies) is read from the disk; the rest through the server's client.
            .setMediaSourceFactory(DefaultMediaSourceFactory(DefaultDataSource.Factory(context, DataSource.Factory { MemoryFirst(resolving.createDataSource()) })))
            .setLoadControl(load)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .build()
        // Subtitles are read and drawn by the app: the player has no reason to decode the file's own.
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
        exo.addListener(object : Player.Listener {
            override fun onIsPlayingChanged(isPlaying: Boolean) {
                if (isPlaying) hold.until = 0
                if (isPlaying && keyframePlay) {
                    keyframePlay = false
                    exo.setSeekParameters(SeekParameters.CLOSEST_SYNC)
                }
                listener?.onPlayingChanged(isPlaying)
            }

            override fun onPlaybackStateChanged(playbackState: Int) {
                if (playbackState == Player.STATE_READY && keyframeSeek) {
                    keyframeSeek = false
                    if (exo.currentPosition > 1_000) exo.seekTo(exo.currentPosition)
                    exo.playWhenReady = wanted
                }
                listener?.onState(state)
            }

            override fun onPositionDiscontinuity(oldPosition: Player.PositionInfo, newPosition: Player.PositionInfo, reason: Int) {
                if (reason == Player.DISCONTINUITY_REASON_SEEK) listener?.onSeeked()
            }

            override fun onTracksChanged(tracks: Tracks) {
                listener?.onAudioTracks()
            }

            override fun onRenderedFirstFrame() {
                listener?.onFirstFrame()
            }

            override fun onVideoSizeChanged(videoSize: VideoSize) {
                // A software decoder (the app's FFmpeg, ADR 0042) reports square pixels: an anamorphic DVD keeps
                // its shape by the ratio the stream's format carries.
                val ratio = videoSize.pixelWidthHeightRatio.takeIf { it != 1f } ?: exo.videoFormat?.pixelWidthHeightRatio ?: 1f
                listener?.onVideoSize(videoSize.width, videoSize.height, ratio)
            }

            override fun onPlayerError(error: PlaybackException) {
                val lastDecoder = if (options.localAudioRetry) PlaybackException.ERROR_CODE_DECODING_RESOURCES_RECLAIMED else PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED
                val decoder = error.errorCode in PlaybackException.ERROR_CODE_DECODER_INIT_FAILED..lastDecoder
                val output = options.localAudioRetry &&
                    error.errorCode in PlaybackException.ERROR_CODE_AUDIO_TRACK_INIT_FAILED..PlaybackException.ERROR_CODE_AUDIO_TRACK_OFFLOAD_INIT_FAILED
                val what = "${error.errorCodeName}: ${error.cause?.message ?: error.message}"
                if (decoder || output) failedAudio = error to decoder
                listener?.onFailure(
                    when {
                        decoder || output ->
                            // Which decoder: the sound's failing must not take the picture's format off the declaration.
                            MediaPlayer.Failure.Decoder(audio = output || MimeTypes.isAudio((error as? ExoPlaybackException)?.rendererFormat?.sampleMimeType), detail = what)
                        error.errorCode == PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS ||
                            error.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED -> MediaPlayer.Failure.Network
                        isStuckPlaylist(error) -> MediaPlayer.Failure.Stuck
                        else -> MediaPlayer.Failure.Other(error)
                    },
                )
            }
        })
    }

    override fun holdStart(bufferMs: Long, maxMs: Long) {
        hold.bufferUs = bufferMs * 1000
        hold.until = if (bufferMs > 0) System.currentTimeMillis() + maxMs else 0
    }

    override fun load(url: String, hls: Boolean, growing: Boolean, startMs: Long) {
        tooSlowSent = false
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon().clearOverridesOfType(C.TRACK_TYPE_AUDIO).build()
        if (options.keyframeStart) {
            exo.setSeekParameters(SeekParameters.PREVIOUS_SYNC)
            keyframePlay = true
            keyframeSeek = true
            wanted = exo.playWhenReady
            exo.playWhenReady = false
        }
        val item = MediaItem.Builder().setUri(url)
        if (hls) {
            item.setMimeType(MimeTypes.APPLICATION_M3U8)
            // The server's playlist grows as it converts: never let the player treat it as a broadcast to catch up with.
            item.setLiveConfiguration(MediaItem.LiveConfiguration.Builder().setMinPlaybackSpeed(1f).setMaxPlaybackSpeed(1f).build())
        }
        exo.setMediaItem(item.build(), startMs)
        exo.prepare()
    }

    override fun loadLive(url: String) {
        tooSlowSent = false
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon().clearOverridesOfType(C.TRACK_TYPE_AUDIO).build()
        // No start position and no speed bounds: Media3 starts at the broadcast's edge and keeps its own distance to it.
        exo.setMediaItem(MediaItem.Builder().setUri(url).setMimeType(MimeTypes.APPLICATION_M3U8).build())
        exo.prepare()
    }

    override fun seekToLive() {
        exo.seekToDefaultPosition()
        exo.prepare()
    }

    override val liveLagMs: Long?
        get() {
            val timeline = exo.currentTimeline
            if (timeline.isEmpty || !exo.isCurrentMediaItemLive) return null
            val edge = timeline.getWindow(exo.currentMediaItemIndex, androidx.media3.common.Timeline.Window()).defaultPositionMs
            return (edge - exo.currentPosition).coerceAtLeast(0)
        }

    override fun retry() = exo.prepare()

    override fun stop() = exo.stop()

    /** Whether the picture is decoded by the app's own FFmpeg (ADR 0042), and whether it was found too slow already. */
    private var carriedVideo = false
    private var tooSlowSent = false

    override var videoDecoder: String? = null
        private set

    /**
     * Our decoder falling behind: Media3 reports dropped pictures by fifties ([DefaultRenderersFactory]'s threshold),
     * with the time they took to add up. Fifty within half a minute of playing (one picture in fifteen at 25 fps) is
     * a stutter anyone sees: the phone remembers it, and the film goes back to the server to be converted.
     */
    private val stutter = object : AnalyticsListener {
        override fun onVideoDecoderInitialized(eventTime: AnalyticsListener.EventTime, decoderName: String, initializedTimestampMs: Long, initializationDurationMs: Long) {
            videoDecoder = decoderName
            // Ours, or Android's own software decoders (c2.android, OMX.google): both can fall behind on a phone.
            carriedVideo = decoderName.startsWith(CarriedDecoders.VIDEO_DECODER_NAME) ||
                decoderName.startsWith("c2.android.") || decoderName.startsWith("OMX.google.")
        }

        override fun onDroppedVideoFrames(eventTime: AnalyticsListener.EventTime, droppedFrames: Int, elapsedMs: Long) {
            if (!carriedVideo || tooSlowSent || droppedFrames < TOO_SLOW_DROPS || elapsedMs > TOO_SLOW_WINDOW_MS) return
            val format = exo.videoFormat ?: return
            val codec = CarriedDecoders.videoCodec(format.sampleMimeType) ?: when (format.sampleMimeType) {
                MimeTypes.VIDEO_AV1 -> "av1"
                MimeTypes.VIDEO_VP9 -> "vp9"
                MimeTypes.VIDEO_H264 -> "h264"
                else -> null
            } ?: return
            tooSlowSent = true
            slow?.record(codec, format.height, format.colorInfo?.lumaBitdepth?.takeIf { it != Format.NO_VALUE })
            listener?.onFailure(MediaPlayer.Failure.TooSlow)
        }
    }

    init {
        exo.addAnalyticsListener(stutter)
    }

    /** A keyframe start waits to be ready in pause; [wanted] is what the player was asked meanwhile. */
    private var keyframeSeek = false
    private var keyframePlay = false
    private var wanted = false

    override var playWhenReady: Boolean
        get() = if (keyframeSeek) wanted else exo.playWhenReady
        set(value) {
            if (keyframeSeek) wanted = value else exo.playWhenReady = value
        }

    /** The last failure of a decoder or of the sound's output, and whether it was a decoder's. */
    private var failedAudio: Pair<PlaybackException, Boolean>? = null

    /**
     * The sound format FFmpeg's decoder takes: the set's decoders are hidden from the player for it, so the track goes
     * to FFmpeg at the next prepare. Disabling the set's audio renderer instead left the film silent: the track stayed
     * mapped to it (tried 2026-11-24).
     */
    @Volatile private var ffmpegAudio: String? = null

    override fun newTitle() {
        // FFmpeg took one film's sound: the next goes to the set's decoders again.
        ffmpegAudio = null
    }

    override fun retryAudioHere(): String? {
        if (!options.localAudioRetry) return null
        val (error, decoder) = failedAudio ?: return null
        val exoError = error as? ExoPlaybackException
        val format = exoError?.rendererFormat?.takeIf { MimeTypes.isAudio(it.sampleMimeType) } ?: exo.audioFormat
        val mime = format?.sampleMimeType
        val step = mime?.let {
            audioRetryStep(
                channels = format.channelCount,
                stereoOn = StereoDownmix.on,
                ffmpegTried = ffmpegAudio != null,
                ffmpegDecodes = ffmpegDecodes(it),
                ffmpegDecoderFailed = decoder && exoError?.rendererName == CarriedRenderers.ISOLATED_NAME,
            )
        }
        when (step) {
            "stereo" -> StereoDownmix.on = true
            "ffmpeg" -> ffmpegAudio = mime
            // The server converts the sound now: the set's decoders take the next one again.
            else -> { ffmpegAudio = null; return null }
        }
        exo.seekTo(exo.currentPosition)
        exo.prepare()
        return step
    }

    override val isPlaying get() = exo.isPlaying

    override val state: MediaPlayer.State
        get() = when (exo.playbackState) {
            Player.STATE_BUFFERING -> MediaPlayer.State.Buffering
            Player.STATE_READY -> MediaPlayer.State.Ready
            Player.STATE_ENDED -> MediaPlayer.State.Ended
            else -> MediaPlayer.State.Idle
        }

    override fun seekTo(ms: Long) = exo.seekTo(ms)

    override fun setSpeed(speed: Float) = exo.setPlaybackSpeed(speed)

    override val positionMs get() = exo.currentPosition

    override val knownDurationMs get() = exo.duration.takeIf { it != C.TIME_UNSET }

    override val bufferedMs get() = exo.totalBufferedDuration

    override fun selectAudio(index: Int, count: Int, language: String?) {
        val groups = exo.currentTracks.groups.filter { it.type == C.TRACK_TYPE_AUDIO }
        if (groups.isEmpty()) return
        // By its place only when the player lists as many tracks as the server: otherwise by language.
        val group = groups.takeIf { count <= 0 || it.size == count }?.getOrNull(index)?.takeIf { index >= 0 }
            ?: groups.firstOrNull { sameLanguage(it.getTrackFormat(0).language, language) }
            ?: return
        if (group.isSelected) return
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon()
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
            .build()
    }

    override fun takeThroughput() = link.take()

    override fun setToken(token: String?) = this.token.set(token)

    override fun release() = exo.release()
}

/** Whether the app's FFmpeg reads this sound (its library loaded, the decoder built in), found by name as the renderer. */
private fun ffmpegDecodes(mime: String): Boolean = runCatching {
    val lib = Class.forName("androidx.media3.decoder.ffmpeg.FfmpegLibrary")
    lib.getMethod("isAvailable").invoke(null) == true && lib.getMethod("supportsFormat", String::class.java).invoke(null, mime) == true
}.getOrDefault(false)

/**
 * The player's clock runs on the sound: told the sound is `delay` behind where it is, the player shows each picture
 * that much later. A sound bar on the TV's line output adds a delay the TV does not report; this answers it, decoded
 * or passed through.
 */
@OptIn(UnstableApi::class)
private class DelayedAudioSink(sink: AudioSink, private val delay: () -> Long) : ForwardingAudioSink(sink) {
    override fun getCurrentPositionUs(sourceEnded: Boolean): Long {
        val p = super.getCurrentPositionUs(sourceEnded)
        return if (p == AudioSink.CURRENT_POSITION_NOT_SET) p else p - delay()
    }
}

/** Dropped pictures, and within how long, that make our decoder too slow for a picture: see Media3Player.stutter. */
private const val TOO_SLOW_DROPS = 50
private const val TOO_SLOW_WINDOW_MS = 30_000L

/** The player's verdict on a list that stopped growing, wherever it hides it among the causes. */
@OptIn(UnstableApi::class)
internal fun isStuckPlaylist(error: Throwable): Boolean =
    generateSequence(error) { it.cause }.take(8).any { it is HlsPlaylistTracker.PlaylistStuckException }

/**
 * What the link really carries: bytes read over the time spent reading them. The player's own estimate only moves at
 * the end of a transfer, which a film sent whole never reaches, and its wait while the buffer is full is no measure
 * either: only the time inside a read counts.
 */
internal class LinkMeter {
    private val bytes = AtomicLong()
    private val nanos = AtomicLong()

    fun add(read: Int, took: Long) {
        bytes.addAndGet(read.toLong())
        nanos.addAndGet(took)
    }

    /** The rate since the last answer, once a mebibyte has passed; null until then. */
    fun take(): Long? {
        if (bytes.get() < 1_048_576 || nanos.get() <= 0) return null
        val b = bytes.getAndSet(0)
        val n = nanos.getAndSet(0)
        return if (n > 0) (b * 8.0 * 1e9 / n).toLong() else null
    }
}

/**
 * Media3's buffering, with one rule of the web's (adaptive.ts): a start asked to wait ([Media3Player.holdStart]) does
 * not begin before [bufferUs] are buffered, until [until] at most. A rebuffering is Media3's alone.
 */
@OptIn(UnstableApi::class)
private class StartHold(private val inner: LoadControl) : LoadControl by inner {
    /** Until when a start is held (wall clock, ms); 0: not held. */
    @Volatile var until = 0L
    @Volatile var bufferUs = 0L

    // Kotlin's "by" forwards only LoadControl's abstract methods: its Java default ones fall back to their deprecated
    // forms, which throw ("getBackBufferDurationUs not implemented", 2026-11-28). The ones ExoPlayer calls go to inner.
    override fun onPrepared(playerId: PlayerId) = inner.onPrepared(playerId)
    override fun onTracksSelected(p: LoadControl.Parameters, groups: TrackGroupArray, selections: Array<out ExoTrackSelection>) =
        inner.onTracksSelected(p, groups, selections)
    override fun onStopped(playerId: PlayerId) = inner.onStopped(playerId)
    override fun onReleased(playerId: PlayerId) = inner.onReleased(playerId)
    override fun getBackBufferDurationUs(playerId: PlayerId): Long = inner.getBackBufferDurationUs(playerId)
    override fun retainBackBufferFromKeyframe(playerId: PlayerId): Boolean = inner.retainBackBufferFromKeyframe(playerId)
    override fun shouldContinueLoading(p: LoadControl.Parameters): Boolean = inner.shouldContinueLoading(p)
    override fun shouldContinuePreloading(playerId: PlayerId, timeline: Timeline, id: MediaSource.MediaPeriodId, bufferedDurationUs: Long): Boolean =
        inner.shouldContinuePreloading(playerId, timeline, id, bufferedDurationUs)

    override fun shouldStartPlayback(p: LoadControl.Parameters): Boolean {
        if (until > 0 && !p.rebuffering && System.currentTimeMillis() < until && p.bufferedDurationUs < bufferUs) return false
        return inner.shouldStartPlayback(p)
    }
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

/**
 * The next episode's first seconds, read from memory when they were downloaded during the countdown (Prefetch): a
 * whole file asked for at an address held there is served from it, once; anything else goes to the network. A
 * response from memory carries no transfer time, so the automatic quality learns nothing from it.
 */
@OptIn(UnstableApi::class)
private class MemoryFirst(private val network: DataSource) : DataSource {
    private var memory: ByteArrayDataSource? = null
    private var from: DataSource? = null
    private val listeners = ArrayList<androidx.media3.datasource.TransferListener>()

    override fun addTransferListener(transferListener: androidx.media3.datasource.TransferListener) {
        listeners += transferListener
        network.addTransferListener(transferListener)
    }

    override fun open(dataSpec: DataSpec): Long {
        val whole = dataSpec.position == 0L && dataSpec.length == C.LENGTH_UNSET.toLong()
        val held = if (whole) Prefetch.claim(dataSpec.uri.toString()) else null
        val bytes = held?.let { d -> runCatching { runBlocking { d.await() } }.getOrNull() }
        if (bytes != null) {
            val m = ByteArrayDataSource(bytes)
            memory = m
            from = m
            return m.open(dataSpec)
        }
        from = network
        return network.open(dataSpec)
    }

    override fun read(buffer: ByteArray, offset: Int, length: Int): Int = from!!.read(buffer, offset, length)

    override fun getUri(): Uri? = from?.uri

    override fun getResponseHeaders(): Map<String, List<String>> = from?.responseHeaders ?: emptyMap()

    override fun close() {
        val f = from
        from = null
        memory = null
        f?.close()
    }
}
