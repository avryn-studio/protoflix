package dev.protoflix.mobile.android.cast

import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.core.playback.MediaPlayer.Failure
import dev.protoflix.core.playback.MediaPlayer.State
import dev.protoflix.core.playback.TOKEN_PATH
import dev.protoflix.mobile.cast.CastDevice
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * A Cast receiver as the player of [dev.protoflix.core.playback.Playback]: the address goes to Google's Default Media
 * Receiver, which reads it from the server itself; positions and states come back from its MEDIA_STATUS. Playback
 * opens the session with the receiver's capabilities (chromecast@1), renews it, reports progress and seeks as for the
 * phone's own player. Everything here runs on the main thread.
 *
 * A change the receiver cannot take in place (a renewed token, other subtitles) loads the address again at the same
 * position: a second of waiting on the TV, every few hours for the token.
 */
internal class CastPlayer(private val device: CastDevice, private val title: () -> String?) : MediaPlayer {
    override var listener: MediaPlayer.Listener? = null

    private val main = Handler(Looper.getMainLooper())
    private var link: CastLink? = null
    private var app: CastMessages.App? = null
    private var request = 0
    /** What plays, or is to play, on the receiver. */
    private var current: CastMessages.Load? = null
    private var loadQueued = false
    private var mediaSession: Int? = null
    private var _state = State.Idle
    private var playing = false
    private var wantPlay = true
    private var lastPos = 0L
    private var lastAt = 0L
    private var duration: Long? = null
    private var pictured = false
    private var seeking = false
    private var released = false
    private val _volume = MutableStateFlow<Double?>(null)
    val volume: StateFlow<Double?> = _volume.asStateFlow()

    private val poll = object : Runnable {
        override fun run() {
            val a = app
            if (released || a == null) return
            if (mediaSession != null) link?.send(a.transportId, CastWire.MEDIA, CastMessages.getStatus(next()))
            main.postDelayed(this, POLL_MS)
        }
    }

    private fun next() = ++request

    private fun ensureLink() {
        if (link != null || released) return
        link = CastLink(device.host, device.port, ::onMessage, ::onClosed).also { l ->
            l.open { l.send(CastLink.PLATFORM, CastWire.RECEIVER, CastMessages.launch(next())) }
        }
    }

    private fun onClosed() {
        val wasOpen = link != null
        link = null
        app = null
        mediaSession = null
        main.removeCallbacks(poll)
        // A link lost under a film: Playback asks again, which opens a new one.
        if (!released && wasOpen) listener?.onFailure(Failure.Network)
    }

    private fun onMessage(m: CastWire.Message) {
        val type = CastMessages.type(m.payload)
        when (m.namespace) {
            CastWire.RECEIVER -> {
                CastMessages.volume(m.payload)?.let { _volume.value = it }
                if (type == "LAUNCH_ERROR") return fail("the receiver did not start")
                if (type != "RECEIVER_STATUS") return
                val a = CastMessages.app(m.payload)
                when {
                    a != null && a.transportId != app?.transportId -> {
                        app = a
                        link?.send(a.transportId, CastWire.CONNECTION, CastMessages.simple("CONNECT"))
                        flushLoad()
                        main.removeCallbacks(poll)
                        main.postDelayed(poll, POLL_MS)
                    }
                    // Another phone took the TV, or its own remote closed the player.
                    a == null && app != null -> {
                        app = null
                        mediaSession = null
                        setPlaying(false)
                        setState(State.Idle)
                        if (!released) listener?.onFailure(Failure.Network)
                    }
                }
            }
            CastWire.MEDIA -> when (type) {
                "MEDIA_STATUS" -> CastMessages.media(m.payload)?.let(::onMedia)
                "LOAD_FAILED", "LOAD_CANCELLED" -> if (type == "LOAD_FAILED") fail("the receiver could not load the address")
                "INVALID_REQUEST", "INVALID_PLAYER_STATE" -> android.util.Log.w("ProtoFlix", "cast: ${m.payload.take(200)}")
            }
        }
    }

    private fun onMedia(s: CastMessages.Media) {
        mediaSession = s.mediaSessionId
        s.durationMs?.let { duration = it }
        place(s.positionMs)
        when (s.state) {
            "PLAYING", "PAUSED" -> {
                setState(State.Ready)
                setPlaying(s.state == "PLAYING")
                if (!pictured) {
                    pictured = true
                    listener?.onFirstFrame()
                }
            }
            "BUFFERING", "LOADING" -> setState(State.Buffering)
            "IDLE" -> when (s.idleReason) {
                "FINISHED" -> { setPlaying(false); setState(State.Ended) }
                "ERROR" -> fail("the receiver failed to play")
            }
        }
        if (seeking && s.state != "BUFFERING") {
            seeking = false
            listener?.onSeeked()
        }
    }

    /** The receiver could not play it: the server may convert what it gave as it was. */
    private fun fail(why: String) {
        setPlaying(false)
        listener?.onReport("cast_failed", why)
        listener?.onFailure(Failure.Decoder(detail = "cast: $why"))
    }

    private fun place(ms: Long) {
        lastPos = ms
        lastAt = SystemClock.elapsedRealtime()
    }

    private fun setState(s: State) {
        if (_state == s) return
        _state = s
        listener?.onState(s)
    }

    private fun setPlaying(p: Boolean) {
        if (playing == p) return
        place(positionMs)
        playing = p
        listener?.onPlayingChanged(p)
    }

    /** The LOAD goes once the call that made it is over: the subtitles Playback chooses next ride with it. */
    private fun queueLoad() {
        ensureLink()
        if (loadQueued) return
        loadQueued = true
        main.post {
            loadQueued = false
            flushLoad()
        }
    }

    private fun flushLoad() {
        val a = app ?: return
        val l = current ?: return
        mediaSession = null
        link?.send(a.transportId, CastWire.MEDIA, CastMessages.load(next(), a.sessionId, l.copy(title = title()), wantPlay))
    }

    /** Loads [current] again where it is now (a new token, other subtitles), if the receiver already has it. */
    private fun reload(change: (CastMessages.Load) -> CastMessages.Load) {
        val c = current ?: return
        val changed = change(c)
        if (changed == c) return
        val playingNow = mediaSession != null
        current = if (playingNow) changed.copy(startMs = positionMs) else changed
        if (playingNow) {
            setState(State.Buffering)
            queueLoad()
        }
    }

    override fun load(url: String, hls: Boolean, growing: Boolean, startMs: Long) {
        current = CastMessages.Load(url, hls, startMs, null, current?.subtitleUrl, current?.subtitleLanguage)
        duration = null
        seeking = false
        place(startMs)
        setState(State.Buffering)
        queueLoad()
    }

    override fun showText(url: String?, language: String?) = reload { it.copy(subtitleUrl = url, subtitleLanguage = language) }

    override fun setToken(token: String?) {
        if (token == null) return
        fun swap(u: String?) = u?.let { TOKEN_PATH.replace(it) { "/media/s/$token/" } }
        reload { it.copy(url = swap(it.url)!!, subtitleUrl = swap(it.subtitleUrl)) }
    }

    override fun retry() {
        val c = current ?: return
        current = c.copy(startMs = positionMs)
        queueLoad()
    }

    override fun stop() {
        val a = app
        val id = mediaSession
        if (a != null && id != null) link?.send(a.transportId, CastWire.MEDIA, CastMessages.media("STOP", next(), id))
        mediaSession = null
        current = null
        setPlaying(false)
        setState(State.Idle)
    }

    override var playWhenReady: Boolean
        get() = wantPlay
        set(v) {
            wantPlay = v
            val a = app ?: return
            val id = mediaSession ?: return
            link?.send(a.transportId, CastWire.MEDIA, CastMessages.media(if (v) "PLAY" else "PAUSE", next(), id))
        }

    override val isPlaying: Boolean get() = playing
    override val state: State get() = _state

    override fun seekTo(ms: Long) {
        place(ms)
        val a = app
        val id = mediaSession
        if (a == null || id == null) {
            current = current?.copy(startMs = ms)
            return
        }
        seeking = true
        link?.send(a.transportId, CastWire.MEDIA, CastMessages.seek(next(), id, ms))
    }

    override val positionMs: Long
        get() {
            val moved = if (playing) SystemClock.elapsedRealtime() - lastAt else 0
            val at = lastPos + moved
            return duration?.let { at.coerceAtMost(it) } ?: at
        }

    override val knownDurationMs: Long? get() = duration
    override val bufferedMs: Long get() = 0
    override fun selectAudio(index: Int, count: Int, language: String?) = Unit
    override fun takeThroughput(): Long? = null

    fun setVolume(level: Double) {
        _volume.value = level
        link?.send(CastLink.PLATFORM, CastWire.RECEIVER, CastMessages.setVolume(next(), level))
    }

    override fun release() {
        if (released) return
        released = true
        main.removeCallbacks(poll)
        val l = link
        // The TV's player closes with the phone's: nothing goes on playing on its own.
        app?.let { l?.send(CastLink.PLATFORM, CastWire.RECEIVER, CastMessages.stopApp(next(), it.sessionId)) }
        main.postDelayed({ l?.close() }, CLOSE_AFTER_MS)
        listener = null
    }

    private companion object {
        const val POLL_MS = 5_000L
        const val CLOSE_AFTER_MS = 600L
    }
}
