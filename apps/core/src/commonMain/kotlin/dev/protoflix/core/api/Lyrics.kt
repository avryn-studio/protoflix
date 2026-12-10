package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/** A line of lyrics: [at_ms] its moment when the lyrics are synced; an empty [text] is a blank between two verses. */
@Serializable
data class LyricLine(val at_ms: Long? = null, val text: String = "")

/** A song's lyrics (ADR 0057, lot 6), read from a `.lrc` or `.txt` beside it: [synced] when each line has its moment. */
@Serializable
data class Lyrics(val synced: Boolean = false, val lines: List<LyricLine> = emptyList(), val source: String = "") {
    /** The line sung at [ms], or -1 before the first: the last whose moment is reached. */
    fun lineAt(ms: Long): Int {
        if (!synced) return -1
        var at = -1
        for ((i, l) in lines.withIndex()) {
            val t = l.at_ms ?: continue
            if (t <= ms) at = i else break
        }
        return at
    }
}

/** The lyrics of a song of the library, or null when it has none (404). */
suspend fun Api.lyrics(trackId: String): Lyrics? = try {
    get("/api/v1/music/tracks/${esc(trackId)}/lyrics", Lyrics.serializer())
} catch (e: ApiError) {
    if (e.status == 404) null else throw e
}
