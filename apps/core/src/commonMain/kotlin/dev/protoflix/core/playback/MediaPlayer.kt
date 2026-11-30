package dev.protoflix.core.playback

/**
 * The platform's player, as [Playback] drives it: Media3 on Android, AVPlayer on iOS. It plays one address on its own
 * timeline and reports what happens; it decides nothing about what to ask the server for.
 */
interface MediaPlayer {
    enum class State { Idle, Buffering, Ready, Ended }

    sealed interface Failure {
        /** A decoder that claimed this stream and could not: the sound's ([audio]) or the picture's. */
        data class Decoder(val audio: Boolean = false) : Failure
        /** The app's own decoder (ADR 0042) could not keep up with this picture: the server converts it instead. */
        data object TooSlow : Failure
        /** The connection, or an HTTP refusal: a new session may do. */
        data object Network : Failure
        /** A playlist that stopped growing for a moment: a conversion just started. */
        data object Stuck : Failure
        data class Other(val cause: Throwable?) : Failure
    }

    interface Listener {
        fun onPlayingChanged(playing: Boolean) {}
        fun onState(state: State) {}
        fun onFirstFrame() {}
        fun onVideoSize(width: Int, height: Int, pixelRatio: Float) {}
        /** The player jumped because it was asked to: not a stall of the network. */
        fun onSeeked() {}
        /** The audio tracks of the file are known: the chosen one can now be picked in it. */
        fun onAudioTracks() {}
        fun onFailure(failure: Failure) {}
    }

    var listener: Listener?

    /** Plays [url] from [startMs] of its own timeline. [growing]: an HLS playlist the server is still writing. */
    fun load(url: String, hls: Boolean, growing: Boolean, startMs: Long)

    /**
     * Plays a broadcast ([url], an HLS playlist the server keeps sliding): from its live edge, kept there at the
     * player's own pace. The default reads it as any playlist, from its start.
     */
    fun loadLive(url: String) = load(url, hls = true, growing = false, startMs = 0)

    /**
     * The next [load] waits for [bufferMs] of buffer before it starts, [maxMs] at most, instead of the platform's
     * usual start on a sliver: for a stream that leaves the link little room (Playback decides). Ends once it plays;
     * a [bufferMs] of 0 holds nothing. The default ignores it.
     */
    fun holdStart(bufferMs: Long, maxMs: Long) {}

    /** Back to the live edge of a broadcast, after a pause. */
    fun seekToLive() {}

    /** How far behind the live edge a broadcast plays; null for anything else, or where the platform cannot say. */
    val liveLagMs: Long? get() = null

    /** Reads the current address again, after a [Failure.Stuck]. */
    fun retry()

    /** Stops loading and frees the decoders; [load] starts again. */
    fun stop() {}

    var playWhenReady: Boolean
    val isPlaying: Boolean
    val state: State

    fun seekTo(ms: Long)

    /** On the player's own timeline. */
    val positionMs: Long

    /** How much of the address is known; null while unknown. For a growing playlist, how much is produced. */
    val knownDurationMs: Long?

    val bufferedMs: Long

    /**
     * In a file sent whole, which holds every audio track: plays the one at [index] in the file's order, or failing
     * that the first in [language].
     */
    fun selectAudio(index: Int, language: String?)

    /** What the link carried since the last call, in bits per second; null until enough has been read to say. */
    fun takeThroughput(): Long?

    /** The token in the media addresses: a renewal swaps it in the next requests, with no hiccup. */
    fun setToken(token: String?)

    fun release()
}

/** The playback token in a media address, `/media/s/<token>/…`. */
val TOKEN_PATH = Regex("""/media/s/([^/]+)/""")
