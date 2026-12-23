package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.serializer

/*
 * « Demandes » (ADR 0071): asking the administrator for a title the server does not have, and following what became of
 * it. The module's id is in [Api.modules] while it is on.
 */

const val REQUESTS_MODULE = "requests"

/** The server's bound for a note, in characters. */
const val REQUEST_NOTE_MAX = 280

/** What this account asked for. [state]: pending, accepted, refused or arrived; [season] null: the film, or the whole series. */
@Serializable
data class TitleRequest(
    /** This account's own part in the request, for [Api.withdrawRequest]. */
    val id: String,
    val title_id: String = "",
    val kind: String = "movie",
    val title: String = "",
    val year: Int? = null,
    val season: Int? = null,
    val poster_url: String? = null,
    val state: String = "pending",
    /** The administrator's word with a refusal. */
    val reason: String = "",
    val note: String = "",
    val asked_at: String? = null,
    val decided_at: String? = null,
    val arrived_at: String? = null,
    /** Its page, once this account can open it. */
    val item_id: String? = null,
) {
    /** Still waited for: taking it out of the list withdraws it. */
    val open: Boolean get() = state == "pending" || state == "accepted"
}

@Serializable
data class MyRequests(val items: List<TitleRequest> = emptyList(), val waiting: Int = 0, val waiting_max: Int? = null)

/** What this account asks already of a title found. */
@Serializable
data class AskedPart(val id: String, val season: Int? = null, val state: String = "pending")

@Serializable
data class RequestSeason(val number: Int, val title: String = "", val year: Int? = null, val episodes: Int = 0, val here: Boolean = false)

/** A film or a series the source of titles knows; [seasons] only when the title is read by itself ([Api.requestTitle]). */
@Serializable
data class RequestTitle(
    val id: String,
    val kind: String = "movie",
    val title: String = "",
    val year: Int? = null,
    val overview: String = "",
    val poster_url: String? = null,
    /** Already here, and this account can open it. */
    val item_id: String? = null,
    val asked: List<AskedPart> = emptyList(),
    val seasons: List<RequestSeason> = emptyList(),
) {
    /** What was asked of the film, or of the whole series, and not refused. */
    val askedWhole: AskedPart? get() = asked.firstOrNull { it.season == null && it.state != "refused" }

    /** The film or the whole series can still be asked for. */
    val wholeFree: Boolean get() = item_id == null && askedWhole == null

    /** The seasons neither here nor asked for already. */
    val freeSeasons: List<RequestSeason>
        get() = seasons.filter { s -> !s.here && asked.none { it.season == s.number && it.state != "refused" } }
}

@Serializable
internal data class RequestTitles(val items: List<RequestTitle> = emptyList())

@Serializable
internal data class RequestInput(val title_id: String, val season: Int? = null, val note: String = "")

/** What this account asked for, the latest first; 403 `module_disabled` when the module is off. */
suspend fun Api.myRequests(): MyRequests = get("/api/v1/me/requests", MyRequests.serializer())

/** Films and series to ask for, found at the server's source of titles. */
suspend fun Api.searchRequests(q: String): List<RequestTitle> = get("/api/v1/me/requests/search?q=${esc(q)}", RequestTitles.serializer()).items

/** One of them, with its seasons. */
suspend fun Api.requestTitle(id: String): RequestTitle = get("/api/v1/me/requests/titles/${esc(id)}", RequestTitle.serializer())

suspend fun Api.askTitle(titleId: String, season: Int?, note: String = ""): TitleRequest =
    call("POST", "/api/v1/me/requests", Wire.encodeToString(RequestInput.serializer(), RequestInput(titleId, season, note)), TitleRequest.serializer())!!

suspend fun Api.withdrawRequest(id: String) {
    call("DELETE", "/api/v1/me/requests/${esc(id)}", null, String.serializer())
}

/** Why the server refused, for each app to say in its own words. */
enum class RequestProblem { Here, Limit, Refused, SourceOff, SourceFails, TooMany, Gone, Off }

/** null: nothing of this module's own, the app's common words do. */
fun requestProblem(e: Throwable): RequestProblem? = when ((e as? ApiError)?.code) {
    "request_already_here" -> RequestProblem.Here
    "request_limit_reached" -> RequestProblem.Limit
    "request_refused" -> RequestProblem.Refused
    "metadata_source_off" -> RequestProblem.SourceOff
    "provider_unavailable" -> RequestProblem.SourceFails
    "rate_limited" -> RequestProblem.TooMany
    "not_found" -> RequestProblem.Gone
    "module_disabled" -> RequestProblem.Off
    else -> null
}
