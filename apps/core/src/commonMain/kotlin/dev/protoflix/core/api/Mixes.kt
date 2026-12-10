package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/** The artist a mix of the day is drawn around. */
@Serializable
data class MixArtist(val id: String = "", val name: String = "")

/**
 * A mix of the day (ADR 0057, lot 6): the radio « mêmes goûts » of an artist listened to lately, one per mix, the same
 * on every device of the account and changing at the listener's midnight. Played as `radio` of [artist]'s id.
 */
@Serializable
data class DailyMix(val n: Int = 1, val artist: MixArtist = MixArtist(), val album: Album = Album(id = ""))

@Serializable
private data class DailyMixes(val mixes: List<DailyMix> = emptyList())

/** Today's mixes for a listener [tzOffsetMin] minutes east of UTC; none from a server that does not draw them. */
suspend fun Api.dailyMixes(tzOffsetMin: Int): List<DailyMix> = try {
    get("/api/v1/music/mixes?tz_offset=${tzOffsetMin.coerceIn(-840, 840)}", DailyMixes.serializer()).mixes.filter { it.artist.id.isNotEmpty() }
} catch (e: ApiError) {
    if (e.status == 404) emptyList() else throw e
}

@Serializable
private data class YtLyrics(val lines: List<String> = emptyList(), val source: String? = null)

/**
 * The lyrics YouTube Music has for a song that passes ([videoId]), never synced; [Lyrics.source] names their provider,
 * to cite under them. Null without lyrics, without the module or with one too old (404, 409, 501).
 */
suspend fun Api.ytLyrics(videoId: String): Lyrics? = try {
    val y = get("/api/v1/music/youtube/lyrics/${esc(videoId)}", YtLyrics.serializer())
    Lyrics(synced = false, lines = y.lines.map { LyricLine(text = it) }, source = y.source.orEmpty())
} catch (e: ApiError) {
    if (e.status == 404 || e.status == 409 || e.status == 501) null else throw e
}
