package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/*
 * The catalogue's review queue (the web's /admin/identifier): titles matched below the confidence threshold, or that
 * the provider did not find, each with its candidates. Nothing is applied without the admin: choose a record, search
 * the provider for another (or give a TMDB id or address), or leave the title as it is.
 */

@Serializable
data class MatchCandidate(
    val provider: String = "tmdb",
    val external_id: String,
    val title: String = "",
    val year: Int? = null,
    val score: Double = 0.0,
    val overview: String? = null,
    /** Through the server (admin only); missing on candidates recorded before the server had them. */
    val poster_url: String? = null,
    /** Only in a search of the provider. */
    val original_title: String? = null,
)

@Serializable
data class ReviewEntry(val item: Item, val candidates: List<MatchCandidate> = emptyList())

@Serializable
private data class ReviewList(val items: List<ReviewEntry> = emptyList())

@Serializable
private data class CandidateList(val items: List<MatchCandidate> = emptyList())

@Serializable
private data class MatchRequest(val provider: String, val external_id: String)

suspend fun Api.catalogReview(): List<ReviewEntry> = get("/api/v1/admin/catalog/review", ReviewList.serializer()).items

/** The provider's records for [q]: films, or series for a series. */
suspend fun Api.searchProvider(q: String, series: Boolean): List<MatchCandidate> =
    get("/api/v1/admin/metadata/search?q=${esc(q)}&kind=${if (series) "series" else "movie"}", CandidateList.serializer()).items

/** Gives [itemId] this record: the title takes its name, images and details. */
suspend fun Api.matchItem(itemId: String, provider: String, externalId: String) {
    call<Unit>("POST", "/api/v1/admin/items/${esc(itemId)}/match", Wire.encodeToString(MatchRequest.serializer(), MatchRequest(provider, externalId)), reader = null)
}

/** The title keeps its current name and leaves the queue. */
suspend fun Api.leaveAsIs(itemId: String) {
    call<Unit>("DELETE", "/api/v1/admin/catalog/review/${esc(itemId)}", reader = null)
}

private val TMDB_ADDRESS = Regex("""themoviedb\.org/(?:[a-z]{2}(?:-[A-Z]{2})?/)?(?:movie|tv)/(\d{1,10})""", RegexOption.IGNORE_CASE)

/** A TMDB id, from the id itself or a themoviedb.org address (film or series); null otherwise. */
fun tmdbId(input: String): String? {
    val s = input.trim()
    if (s.length in 1..10 && s.all { it.isDigit() }) return s
    return TMDB_ADDRESS.find(s)?.groupValues?.get(1)
}
