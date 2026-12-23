package dev.protoflix.core.api

import kotlin.math.pow
import kotlinx.serialization.Serializable

/** What a music file really is, as the server analysed it. */
@Serializable
data class AudioFormat(
    val codec: String = "",
    val bit_depth: Int? = null,
    val sample_rate: Int? = null,
    val channels: Int? = null,
    val lossless: Boolean = false,
    val hi_res: Boolean = false,
) {
    /** "FLAC · 24 bits / 96 kHz", or just the codec; 44.1 kHz is written with the reader's [decimal] separator. */
    fun label(decimal: Char = '.'): String {
        val name = codec.uppercase()
        val depth = bit_depth?.takeIf { it > 0 }
        val rate = sample_rate?.takeIf { it > 0 }?.let {
            if (it % 1000 == 0) "${it / 1000} kHz" else ((it + 50) / 100).let { tenths -> "${tenths / 10}$decimal${tenths % 10} kHz" }
        }
        return if (lossless && depth != null && rate != null) "$name · $depth bits / $rate" else name
    }
}

@Serializable
data class AlbumArtist(val id: String = "", val name: String = "")

@Serializable
data class Album(
    val id: String,
    val title: String = "",
    val artist: AlbumArtist = AlbumArtist(),
    val year: Int? = null,
    val genres: List<String> = emptyList(),
    val compilation: Boolean = false,
    val track_count: Int = 0,
    val duration_ms: Long = 0,
    val format: AudioFormat? = null,
    val cover_url: String? = null,
    val added_at: String = "",
    val tracks: List<MusicTrack> = emptyList(),
)

/** A track: its id is what a playback session is asked for. */
@Serializable
data class MusicTrack(
    val id: String,
    val album_id: String = "",
    val title: String = "",
    val artist: String = "",
    val disc: Int = 1,
    val number: Int = 0,
    val duration_ms: Long = 0,
    val format: AudioFormat? = null,
    val available: Boolean = true,
    /** Set by the app for a playlist's track, which comes from albums of its own; given by the search. */
    val album_title: String? = null,
    /** Given by the search: the cover of the track's album. */
    val cover_url: String? = null,
    val replaygain: ReplayGain? = null,
)

/**
 * The gain that brings a song (or all its album) to the loudness of the others, in dB (ADR 0057, lot 4): from the
 * file's tags, else measured by the server. Within its album a player takes [album_db] (a quiet intro stays quiet),
 * elsewhere [track_db]; absent, the song plays as it is.
 */
@Serializable
data class ReplayGain(val track_db: Double? = null, val album_db: Double? = null) {
    /** The gain for a song heard [inAlbum] (its album played in order) or on its own; null when none is known. */
    fun db(inAlbum: Boolean): Double? = if (inAlbum) album_db ?: track_db else track_db ?: album_db
}

/** What the chosen volume is multiplied by for a gain of [db]: never above 1, so never louder than chosen. */
fun gainFactor(db: Double?): Float {
    if (db == null || db.isNaN()) return 1f
    return minOf(1.0, 10.0.pow(db / 20)).toFloat()
}

@Serializable
data class MusicArtist(val id: String, val name: String = "", val album_count: Int = 0, val cover_url: String? = null, val albums: List<Album> = emptyList())

/** What a search finds in the music: artists, albums and tracks by their name. */
@Serializable
data class MusicSearch(val artists: List<MusicArtist> = emptyList(), val albums: List<Album> = emptyList(), val tracks: List<MusicTrack> = emptyList()) {
    val isEmpty: Boolean get() = artists.isEmpty() && albums.isEmpty() && tracks.isEmpty()
}

/** A playlist of the account's own: no other account sees it, administrator included. */
@Serializable
data class Playlist(
    val id: String,
    val name: String = "",
    val track_count: Int = 0,
    val duration_ms: Long = 0,
    val cover_url: String? = null,
    val entries: List<PlaylistEntry> = emptyList(),
) {
    /** Shown and played like an album: the tracks in their order, each saying the album it is from. */
    fun asAlbum(): Album = Album(
        id = id, title = name, compilation = true, track_count = track_count, duration_ms = duration_ms, cover_url = cover_url,
        tracks = entries.map { it.track.copy(album_title = it.album_title) },
    )
}

@Serializable
data class PlaylistEntry(val entry_id: String, val track: MusicTrack, val album_title: String = "")

@Serializable
data class PlaylistList(val items: List<Playlist> = emptyList())

@Serializable
data class AlbumPage(val items: List<Album> = emptyList(), val next_cursor: String? = null, val total: Int = 0)

@Serializable
data class ArtistPage(val items: List<MusicArtist> = emptyList(), val next_cursor: String? = null, val total: Int = 0)

/** The disc's number is said only when an album has more than one. */
fun trackLabel(t: MusicTrack, discs: Int): String = buildString {
    if (discs > 1) append(t.disc).append('.')
    if (t.number > 0) append(t.number).append(". ")
    append(t.title)
}
