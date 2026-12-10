package dev.protoflix.mobile.music

import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.MusicTrack
import kotlinx.coroutines.flow.StateFlow

/** What plays: an album (or a playlist shown as one), the track in it, and how it goes. */
data class NowPlaying(
    val album: Album,
    val fromPlaylist: Boolean,
    val index: Int,
    val playing: Boolean,
    val waiting: Boolean,
    val failed: Boolean,
) {
    val track: MusicTrack? get() = album.tracks.getOrNull(index)
}

/**
 * The music that plays for the whole app, the screen off or the app in the background: Android's media session on
 * Android (notification, lock screen, headphones), AVAudioSession on iOS. Each track is a playback session of the
 * server, as a film's, told how far it got and closed as the track changes.
 */
/** What follows a track instead of the rest of its album. */
interface MusicQueue {
    fun hasNext(): Boolean

    /** Plays what comes next, when it is there; one that cannot be had is passed over. Asked by the listener (a skip). */
    fun next()

    /** The song came to its end by itself: what comes next, told as played whole. */
    fun ended() = next()

    /** The song before, asked within the first 3 seconds of a song: false when the queue has none, the song restarts. */
    fun previous(): Boolean = false

    /** Where the song playing is: every 10 seconds while it plays, and at a pause. */
    fun position(ms: Long) {}

    /**
     * The song to have ready before this one ends (lot 4: no blank between two songs), as an album of its one track;
     * null when none is sure (a song only passing, a song repeated, nothing more).
     */
    fun upcoming(): Album? = null

    /**
     * The player went on by itself to [to], the song [upcoming] gave, after [playedMs] of the one before: told as
     * ended. False when the queue wants another song meanwhile, which it then plays itself.
     */
    fun movedOn(to: Album, playedMs: Long): Boolean {
        ended()
        return false
    }

    /** The player stopped, or plays something else than this queue. */
    fun left() {}

    /** Whether [other] drives the same listening: a queue handing the player its next song is not left. */
    fun sameAs(other: MusicQueue?): Boolean = this === other
}

/** Where a song starts: [ms] into it (music taken over from another device), [paused] waiting for a touch (at launch). */
data class Start(val ms: Long = 0, val paused: Boolean = false)

/** The sleep timer (lot 5): the music fades out [At] a time (ms since the epoch), or stops at the [EndOfSong]. */
sealed interface Sleep {
    data class At(val epochMs: Long) : Sleep
    data object EndOfSong : Sleep
}

interface MusicPlayer {
    /** Null when nothing plays nor waits in pause. */
    val now: StateFlow<NowPlaying?>

    /** The sleep timer set, null when off. */
    val sleep: StateFlow<Sleep?>

    /** Sets the sleep timer, or takes it off with null. */
    fun setSleep(s: Sleep?)

    /** Read as often as the screen needs, in milliseconds. */
    fun positionMs(): Long
    fun durationMs(): Long

    /**
     * This album from this track; the same album already playing only moves to the track. With a [queue], what comes
     * next is the queue's, not the album's: songs of YouTube Music, each its own album in the library (ADR 0051).
     */
    fun play(api: Api, album: Album, index: Int, fromPlaylist: Boolean, queue: MusicQueue? = null, at: Start = Start())
    /**
     * A song only passing (ADR 0051): read at [url] (the account's token needed, no playback session, no history),
     * shown as [song], an album of its one track; [queue] says what follows.
     */
    fun playPassing(api: Api, song: Album, url: String, queue: MusicQueue?, at: Start = Start())

    fun toggle()
    fun next()
    /** Nothing follows for now: the player waits in pause at the end of the song (a queue may still bring more). */
    fun halt() {}
    /** Back to the start of the track, or to the one before it within its first seconds. */
    fun previous()
    fun seekTo(ms: Long)
    fun stop()
}
