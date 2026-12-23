package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.serializer

/*
 * Titles kept on a phone to watch without a network (mobile plan, step 7): the server makes the copy (the file as it
 * is when the phone plays it, else an MP4 a job converts), the phone downloads it with Range, and on its return to a
 * network sends what was watched meanwhile.
 */

/** One copy the server keeps for the account. [state]: preparing, ready, failed; [progress] while converting. */
@Serializable
data class OfflineCopy(
    val id: String,
    val item_id: String,
    val version_id: String = "",
    val mode: String = "original",
    val quality: String = "original",
    val state: String = "preparing",
    val progress: Double? = null,
    val size_bytes: Long = 0,
    val container: String = "",
    val error: String? = null,
)

@Serializable
data class OfflineRequest(
    val item_id: String,
    val quality: String,
    val capabilities: Capabilities,
)

@Serializable
data class OfflineCopies(val items: List<OfflineCopy> = emptyList())

/** What was watched without a network. [at]: RFC 3339, when it was watched. */
@Serializable
data class OfflineProgress(
    val item_id: String,
    val position_ms: Long,
    val duration_ms: Long,
    val completed: Boolean,
    val at: String,
)

@Serializable
data class OfflineProgressBatch(val entries: List<OfflineProgress>)

/** Asks for a copy; the same request gives back the copy already made. 403 offline_forbidden without the right. */
suspend fun Api.askOffline(r: OfflineRequest): OfflineCopy =
    call("POST", "/api/v1/me/offline", Wire.encodeToString(OfflineRequest.serializer(), r), OfflineCopy.serializer())!!

suspend fun Api.offlineCopies(): List<OfflineCopy> = get("/api/v1/me/offline", OfflineCopies.serializer()).items

suspend fun Api.offlineCopy(id: String): OfflineCopy = get("/api/v1/me/offline/${esc(id)}", OfflineCopy.serializer())

suspend fun Api.removeOffline(id: String) {
    call("DELETE", "/api/v1/me/offline/${esc(id)}", null, reader = String.serializer())
}

/** An address that opens one file without the session's token, for a while (audit 2026-12, D5). */
@Serializable
data class FileTicket(val url: String)

/** The address of a ready copy's file for the system's download manager; null from a server older than these. */
suspend fun Api.offlineTicketUrl(id: String): String? = ticketUrl("/api/v1/me/offline/${esc(id)}/ticket")

/** The TV app's address, for a browser that is not signed in; null from a server older than these. */
suspend fun Api.tvAppTicketUrl(): String? = ticketUrl("/api/v1/clients/android-tv/ticket")

private suspend fun Api.ticketUrl(path: String): String? = try {
    call("POST", path, null, FileTicket.serializer())?.let { absolute(it.url) }
} catch (e: ApiError) {
    if (e.status == 404 || e.status == 405) null else throw e
}

/** The address of a ready copy's file; it asks for the session's token. */
fun Api.offlineFileUrl(id: String): String = absolute("/api/v1/me/offline/${esc(id)}/file")

suspend fun Api.sendOfflineProgress(entries: List<OfflineProgress>) {
    call("POST", "/api/v1/me/offline/progress", Wire.encodeToString(OfflineProgressBatch.serializer(), OfflineProgressBatch(entries)), reader = String.serializer())
}
