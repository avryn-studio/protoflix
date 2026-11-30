package dev.protoflix.core.api

import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import kotlin.time.Duration.Companion.minutes
import kotlin.time.TimeSource

/*
 * YouTube Music in the music page (ADR 0051), as the web draws it (web/src/lib/ytmusic.ts): suggestions drawn from
 * what the module's account listens to, a search, and the pages of albums, artists and playlists. Administrators
 * only. Showing them downloads nothing: a song is downloaded when it is played or added (POST /downloads with its
 * link), then plays from the library, as the album it became.
 */

/** A track, an album, an artist or a playlist of YouTube Music. [link] is what a download takes; none for an artist. */
@Serializable
data class YtItem(
    val kind: String = "",
    val id: String = "",
    val title: String = "",
    val subtitle: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val year: String? = null,
    val seconds: Int? = null,
    /** A Google address, loaded directly, not through the server. */
    val image: String? = null,
    val link: String? = null,
    /** For an album: "album", "single" or "ep", when YouTube Music says it. */
    val release: String? = null,
)

/** A row. [why] says what it was drawn from ("Parce que vous écoutez Nekfeu"). */
@Serializable
data class YtShelf(val id: String = "", val title: String = "", val why: String? = null, val items: List<YtItem> = emptyList())

/** The YouTube part of the music page; [account]: a YouTube account is signed in to the module. */
@Serializable
data class YtHome(val account: Boolean = false, val shelves: List<YtShelf> = emptyList())

@Serializable
private data class YtSearch(val shelves: List<YtShelf> = emptyList())

/** An album (MPREb_…), an artist (UC…) or a playlist (VL…): the item itself, its tracks, and an artist's rows. */
@Serializable
data class YtPage(
    val kind: String = "",
    val id: String = "",
    val title: String = "",
    val subtitle: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val year: String? = null,
    val seconds: Int? = null,
    val image: String? = null,
    val link: String? = null,
    val release: String? = null,
    val tracks: List<YtItem> = emptyList(),
    val shelves: List<YtShelf> = emptyList(),
) {
    val item: YtItem get() = YtItem(kind, id, title, subtitle, artist, album, year, seconds, image, link, release)
}

object YtKind {
    const val TRACK = "track"
    const val ALBUM = "album"
    const val ARTIST = "artist"
    const val PLAYLIST = "playlist"
}

/**
 * The section is not for this account or this server: the module is missing or off (409 `ytmusic_unavailable`),
 * or the account is not an administrator (403), or the server is older than it (404). The app then hides it.
 */
fun ytHidden(e: Throwable): Boolean = e is ApiError && e.status in setOf(403, 404, 409)

/** Built in about 10 s the first time, then kept 30 min by the module; [fresh] draws it again. */
suspend fun Api.ytHome(fresh: Boolean = false): YtHome =
    get("/api/v1/music/youtube" + if (fresh) "?fresh=1" else "", YtHome.serializer())

/** Rows `songs`, `albums`, `artists` and `playlists`. */
suspend fun Api.ytSearch(q: String): List<YtShelf> =
    get("/api/v1/music/youtube/search?q=${esc(q)}", YtSearch.serializer()).shelves

suspend fun Api.ytPage(id: String): YtPage = get("/api/v1/music/youtube/pages/${esc(id)}", YtPage.serializer())

/* The account's own YouTube account (ADR 0059) */

/**
 * The account's own YouTube account: [linked], or the [code] to type on [url] until [until] while a link is under
 * way ([asking]: the code is being asked of Google). [error]: why the last link failed. It only draws the account's
 * own suggestions, history and playlists; the sound still comes through the module's account.
 */
@Serializable
data class YtLink(
    val linked: Boolean = false,
    val asking: Boolean = false,
    val code: String? = null,
    val url: String? = null,
    val until: String? = null,
    val error: String? = null,
)

/** null: the module does not know it yet (before 1.0.9, 501 `ytmusic_too_old`). */
suspend fun Api.ytLink(): YtLink? = try {
    get("/api/v1/music/youtube/link", YtLink.serializer())
} catch (e: ApiError) {
    if (e.status == 501) null else throw e
}

/** Asks Google for a code; it comes in a few seconds ([YtLink.asking], then [YtLink.code]). */
suspend fun Api.ytLinkStart(): YtLink = call("POST", "/api/v1/music/youtube/link", null, YtLink.serializer())!!

/** Unlinks the account, or drops the link under way. */
suspend fun Api.ytUnlink(): YtLink = call("DELETE", "/api/v1/music/youtube/link", null, YtLink.serializer())!!

/* Getting a song: download, then play */

/** Where getting a link stands; [progress] from 0 to 1. */
sealed class YtGet {
    data object Asking : YtGet()
    data class Coming(val progress: Double) : YtGet()
    data class Ready(val albumId: String) : YtGet()
    data class Failed(val error: Throwable) : YtGet()
}

/** No music library takes downloads on this server. */
class NoMusicLibrary : Exception("no music library")

/** The library a download goes to: a music one that accepts downloads, else any music one. */
suspend fun Api.ytLibrary(): String? {
    val libs = libraries()
    return (libs.firstOrNull { it.kind == "music" && it.accepts_downloads } ?: libs.firstOrNull { it.kind == "music" })?.id
}

/**
 * Brings a link into the music library and returns the album it became, telling its progress on the way. [known]
 * is the album an earlier get of the same link became (the app keeps them): if it is still in the library, nothing
 * is downloaded. Gives up after 15 minutes. With Premium, 2 to 6 s a song, about 22 s an album of 10.
 */
suspend fun Api.ytGet(link: String, known: String? = null, onState: (YtGet) -> Unit = {}): Album {
    if (known != null) {
        val a = runCatching { album(known) }.getOrNull()
        if (a != null && a.tracks.isNotEmpty()) return a.also { onState(YtGet.Ready(it.id)) }
    }
    try {
        onState(YtGet.Asking)
        val lib = ytLibrary() ?: throw NoMusicLibrary()
        val id = addDownload(DownloadRequest(DownloadSource("url", url = link), destination_library_id = lib)).id
        val clock = TimeSource.Monotonic.markNow()
        while (true) {
            val d = downloads().firstOrNull { it.id == id } ?: throw ApiError(404, "download_gone")
            if (d.state == "failed") throw ApiError(0, d.error?.code?.ifEmpty { null } ?: "download_failed")
            val work = d.work?.item_id
            if (d.state == "completed" && work != null) {
                val a = album(work)
                onState(YtGet.Ready(a.id))
                return a
            }
            onState(YtGet.Coming(d.progress))
            if (clock.elapsedNow() > 15.minutes) throw ApiError(0, "download_too_long")
            delay(if (d.state == "completed") 800 else 1_200)
        }
    } catch (e: kotlin.coroutines.cancellation.CancellationException) {
        throw e
    } catch (e: Exception) {
        onState(YtGet.Failed(e))
        throw e
    }
}

private fun fold(s: String) = s.lowercase().filter { it.isLetterOrDigit() }

/** Which track of the album a song became: by its title, else the closest, else the first. */
fun ytTrackIndex(album: Album, title: String): Int {
    val want = fold(title)
    val i = album.tracks.indexOfFirst { fold(it.title) == want }
    if (i >= 0) return i
    val j = album.tracks.indexOfFirst { val t = fold(it.title); t.isNotEmpty() && (want.contains(t) || t.contains(want)) }
    return maxOf(0, j)
}

/* Passing songs: the ones a queue chains after the song chosen (ADR 0051, "L'enchaînement") */

/**
 * A song brought only to be heard, kept by the server outside every library (deleted 30 days after it was last
 * played): [state] `coming`, `ready` or `failed`, [progress] from 0 to 1.
 */
@Serializable
data class YtPassing(val state: String = "", val progress: Double = 0.0, val error: String? = null)

/** Asks the server to bring song [videoId] (a track's id) for passing; asked again, it says where it stands. */
suspend fun Api.ytPassing(videoId: String): YtPassing =
    call("POST", "/api/v1/music/youtube/passing/${esc(videoId)}", null, YtPassing.serializer())!!

/**
 * Where a passing song is read, once ready: Ogg Opus, with ranges. No playback session, no history. The address
 * needs the account's token (a client that sends it to the server's own origin).
 */
fun Api.ytPassingAudio(videoId: String): String = absolute("/api/v1/music/youtube/passing/${esc(videoId)}/audio")

/** Brings a passing song until it is ready, asking about once a second; throws when it fails, or after 3 minutes. */
suspend fun Api.ytPass(videoId: String, onProgress: (Double) -> Unit = {}) {
    val clock = TimeSource.Monotonic.markNow()
    while (true) {
        val p = ytPassing(videoId)
        when (p.state) {
            "ready" -> return
            "failed" -> throw ApiError(0, p.error?.ifEmpty { null } ?: "passing_failed")
        }
        onProgress(p.progress)
        if (clock.elapsedNow() > 3.minutes) throw ApiError(0, "passing_too_long")
        delay(1_000)
    }
}
