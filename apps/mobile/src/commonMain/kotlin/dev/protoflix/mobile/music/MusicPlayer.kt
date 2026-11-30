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

    /** Plays what comes next, when it is there; one that cannot be had is passed over. */
    fun next()
}

interface MusicPlayer {
    /** Null when nothing plays nor waits in pause. */
    val now: StateFlow<NowPlaying?>

    /** Read as often as the screen needs, in milliseconds. */
    fun positionMs(): Long
    fun durationMs(): Long

    /**
     * This album from this track; the same album already playing only moves to the track. With a [queue], what comes
     * next is the queue's, not the album's: songs of YouTube Music, each its own album in the library (ADR 0051).
     */
    fun play(api: Api, album: Album, index: Int, fromPlaylist: Boolean, queue: MusicQueue? = null)
    /**
     * A song only passing (ADR 0051): read at [url] (the account's token needed, no playback session, no history),
     * shown as [song], an album of its one track; [queue] says what follows.
     */
    fun playPassing(api: Api, song: Album, url: String, queue: MusicQueue?)

    fun toggle()
    fun next()
    /** Back to the start of the track, or to the one before it within its first seconds. */
    fun previous()
    fun seekTo(ms: Long)
    fun stop()
}
