package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer

/*
 * The administration the apps carry (ADR 0033): the server's routes as they are, read only for what a phone shows.
 * Every right is checked by the server; an app only hides what the account cannot do anyway.
 */

/* Server */

@Serializable
data class EngineState(val name: String = "", val version: String = "", val state: String = "")

@Serializable
data class EncodingState(val hardware: String? = null, val software: String = "")

@Serializable
data class ServerHealth(
    val version: String = "",
    val uptime_ms: Long = 0,
    val os: String = "",
    val arch: String = "",
    val cpus: Int = 0,
    val engine: EngineState = EngineState(),
    val encoding: EncodingState = EncodingState(),
)

/* Guardian (ADR 0032) */

@Serializable
data class GuardianEvent(
    val id: String,
    val kind: String = "",
    val severity: String = "info",
    val path: String? = null,
    val disk_label: String? = null,
    val at: String = "",
    val acknowledged: Boolean = false,
)

@Serializable
data class GuardianVolume(val mount_point: String = "", val free_bytes: Long? = null, val total_bytes: Long? = null, val read_only: Boolean = false)

@Serializable
data class GuardianHealth(val volumes: List<GuardianVolume> = emptyList(), val read_only: Boolean = false, val io_errors: Int? = null)

@Serializable
data class GuardianDisk(
    val id: String,
    val label: String = "",
    val kind: String = "",
    val state: String = "present",
    val server_data: Boolean = false,
    val health: GuardianHealth = GuardianHealth(),
    val redundant: Boolean = false,
    val alerts: Int = 0,
)

@Serializable
data class GuardianChecksums(val enabled: Boolean = false, val files: Int = 0, val hashed: Int = 0, val due: Int = 0, val mismatch: Int = 0, val unreadable: Int = 0)

@Serializable
data class GuardianOverview(
    val checksums: GuardianChecksums = GuardianChecksums(),
    val alerts: List<GuardianEvent> = emptyList(),
    val disks: List<GuardianDisk> = emptyList(),
)

/* Playback in progress */

@Serializable
data class SessionAccount(val id: String = "", val display_name: String = "")

@Serializable
data class SessionEpisode(val season: Int = 0, val number: Int = 0, val title: String = "")

@Serializable
data class AdminSession(
    val id: String,
    val state: String = "",
    val mode: String = "direct_play",
    val duration_ms: Long = 0,
    val position_ms: Long = 0,
    val reasons: List<PlanReason> = emptyList(),
    val account: SessionAccount = SessionAccount(),
    val device: String = "",
    val client: String = "",
    val title: String = "",
    val episode: SessionEpisode? = null,
    val network: String = "local",
    val encoder: String? = null,
    val transcode_speed: Double? = null,
)

/* Libraries and jobs */

@Serializable
data class LibrarySource(val id: String = "", val state: String = "online")

@Serializable
data class LibraryAdmin(val file_count: Int = 0, val size_bytes: Long = 0, val last_scan_at: String? = null, val sources: List<LibrarySource> = emptyList())

@Serializable
data class Library(
    val id: String,
    val name: String = "",
    val kind: String = "",
    val item_count: Int = 0,
    val accepts_downloads: Boolean = false,
    val admin: LibraryAdmin? = null,
)

@Serializable
data class JobError(val code: String = "", val message: String = "", val retryable: Boolean = false)

@Serializable
data class Job(
    val id: String,
    val type: String = "",
    val label: String = "",
    val label_key: String? = null,
    val label_params: Map<String, String> = emptyMap(),
    val state: String = "",
    val attempts: Int = 0,
    val max_attempts: Int = 0,
    val progress: Double? = null,
    val created_at: String = "",
    val finished_at: String? = null,
    val error: JobError? = null,
    val cancelling: Boolean = false,
)

/* Updates (ADR 0027) */

@Serializable
data class LatestVersion(val version: String = "", val released_at: String = "", val notes: String? = null, val size_bytes: Long = 0)

@Serializable
data class UpdateResult(val from: String = "", val to: String = "", val ok: Boolean = false, val rolled_back: Boolean = false, val finished_at: String = "")

@Serializable
data class UpdateStatus(
    val current_version: String = "",
    val managed: Boolean = false,
    val enabled: Boolean = false,
    val state: String = "idle",
    val latest: LatestVersion? = null,
    val progress: Double = 0.0,
    val last_check: String? = null,
    val last_error: String? = null,
    val last_result: UpdateResult? = null,
)

/* Accounts and devices */

@Serializable
data class AccountAdminView(
    val id: String,
    val email: String? = null,
    val display_name: String = "",
    val role: String = "adult",
    val state: String = "active",
    val last_active_at: String? = null,
    val device_count: Int = 0,
    val last_device_name: String? = null,
)

@Serializable
data class Invitation(
    val id: String,
    val code: String? = null,
    val url: String? = null,
    val role: String = "adult",
    val expires_at: String = "",
    val accepted_at: String? = null,
)

@Serializable
data class InvitationRequest(val role: String, val note: String? = null, val password: String? = null)

@Serializable
data class Device(
    val id: String,
    val name: String = "",
    val client: String = "",
    val current: Boolean = false,
    val last_seen_at: String? = null,
    val network: String = "local",
)

/* Downloads (ADR 0017) */

@Serializable
data class DownloadSource(val kind: String, val url: String? = null, val uri: String? = null)

@Serializable
data class DownloadRequest(val source: DownloadSource, val destination_library_id: String? = null)

@Serializable
data class DownloadError(val code: String = "", val message: String = "")

@Serializable
data class Download(
    val id: String,
    val name: String = "",
    val source_kind: String = "",
    val route: String = "",
    val state: String = "",
    val cached_ratio: Double? = null,
    val progress: Double = 0.0,
    val bytes_total: Long? = null,
    val bytes_done: Long = 0,
    val rate_bps: Long = 0,
    /** Held back for what someone is watching; it picks up speed again by itself (ADR 0068). */
    val slowed: Boolean = false,
    val eta_ms: Long? = null,
    /** The file's server refused more connections: how many it takes at once. */
    val source_connections: Int? = null,
    /** The debrid provider's name for the link's host. */
    val hoster: String? = null,
    /** The provider had no server for that host: when this waiting download asks again (resume asks at once). */
    val retry_at: String? = null,
    val error: DownloadError? = null,
    /** "youtube" for music the YouTube Music module fetched (ADR 0051). */
    val origin: String? = null,
    /** What the file became in the catalogue (the album of a track), once it is there. */
    val work: DownloadWork? = null,
    /** What its name says it is, found by the server when it was added, before any file is there. */
    val guess: DownloadGuess? = null,
    /** With the error needs_album: the artist and album the server proposes (the tracks' tags, the name). */
    val album_hint: AlbumHint? = null,
) {
    /** It waits for its owner to say whether it is a film or a series. */
    val needsChoice: Boolean get() = error?.code == "needs_choice"

    /** It waits for its album to be named. */
    val needsAlbum: Boolean get() = error?.code == "needs_album"

    /** The work it is, as best known: what its file became, else what its name named. */
    val workTitle: String? get() = work?.takeIf { !it.gone && it.title.isNotBlank() }?.title ?: guess?.title?.takeIf { it.isNotBlank() }

    /** Its picture (a server path), wide first: the work its file became, else the one its name named. */
    val picture: String? get() = work?.takeIf { !it.gone }?.image ?: guess?.backdrop ?: guess?.image
}

/** What a download became. [gone]: its file has since left the library; it leads nowhere and has no cover. */
@Serializable
data class DownloadWork(val item_id: String, val kind: String = "", val title: String = "", val image: String? = null, val gone: Boolean = false)

/** What a download's name says it is (V2): a film, a series or an album, found at [source]; pictures are server paths. */
@Serializable
data class DownloadGuess(
    val kind: String,
    val source: String = "",
    val title: String = "",
    val year: Int? = null,
    val artist: String? = null,
    val image: String? = null,
    val backdrop: String? = null,
)

@Serializable
data class AlbumHint(val artist: String = "", val album: String = "")

/** A link or a magnet as pasted or shared: what it is for the server, or null when it is neither. */
fun downloadSource(text: String): DownloadSource? {
    val t = text.trim()
    return when {
        t.startsWith("magnet:", ignoreCase = true) -> DownloadSource(kind = "magnet", uri = t)
        t.startsWith("http://", ignoreCase = true) || t.startsWith("https://", ignoreCase = true) -> DownloadSource(kind = "url", url = t)
        else -> null
    }
}

@Serializable
private data class PasswordConfirm(val password: String)

@Serializable
private data class DownloadAction(val action: String)

/** The answer to a download's question: film or series (with a TMDB id or link, or empty), or its album. */
@Serializable
internal data class DownloadClassify(
    val action: String = "classify",
    val kind: String,
    val tmdb: String? = null,
    val artist: String? = null,
    val album: String? = null,
)

@Serializable
private data class ScanRequest(val kind: String)

/* Routes */

/** A request whose answer, if any, the app does not read. */
private suspend fun Api.send(method: String, path: String, body: String? = null) {
    call<Unit>(method, path, body, reader = null)
}

suspend fun Api.adminServer(): ServerHealth = get("/api/v1/admin/server", ServerHealth.serializer())

suspend fun Api.guardian(): GuardianOverview = get("/api/v1/admin/guardian", GuardianOverview.serializer())

suspend fun Api.acknowledgeAlert(id: String) {
    send("POST", "/api/v1/admin/guardian/alerts/${esc(id)}/acknowledge")
}

suspend fun Api.liveSessions(): List<AdminSession> = get("/api/v1/admin/sessions", ListSerializer(AdminSession.serializer()))

/** Ends someone's playback; their player stops (`session_stopped`) rather than opening another. */
suspend fun Api.stopSession(id: String) {
    send("DELETE", "/api/v1/admin/sessions/${esc(id)}")
}

suspend fun Api.libraries(): List<Library> = get("/api/v1/libraries", ListSerializer(Library.serializer()))

suspend fun Api.scanLibrary(id: String, full: Boolean = false) {
    send("POST", "/api/v1/libraries/${esc(id)}/scan", Wire.encodeToString(ScanRequest.serializer(), ScanRequest(if (full) "full" else "incremental")))
}

suspend fun Api.jobs(state: String? = null, limit: Int = 30): Page<Job> =
    get("/api/v1/jobs?limit=$limit" + (state?.let { "&state=${esc(it)}" } ?: ""), Page.serializer(Job.serializer()))

suspend fun Api.retryJob(id: String) {
    send("POST", "/api/v1/jobs/${esc(id)}/retry")
}

suspend fun Api.cancelJob(id: String) {
    send("POST", "/api/v1/jobs/${esc(id)}/cancel")
}

suspend fun Api.updates(): UpdateStatus = get("/api/v1/admin/updates", UpdateStatus.serializer())

suspend fun Api.checkUpdates(): UpdateStatus = call("POST", "/api/v1/admin/updates/check", null, UpdateStatus.serializer())!!

/** Downloads now; installs once nobody is watching. The server restarts in the new version. */
suspend fun Api.applyUpdate() {
    send("POST", "/api/v1/admin/updates/apply")
}

suspend fun Api.accounts(): List<AccountAdminView> = get("/api/v1/accounts", ListSerializer(AccountAdminView.serializer()))

/** Deletes an account for good, its private space included; the server asks its id again in a header. */
suspend fun Api.deleteAccount(id: String) {
    call("DELETE", "/api/v1/accounts/${esc(id)}", null, reader = String.serializer(), extra = mapOf("X-Confirm-Delete" to id))
}

/** Deletes a film from the server's disk, and so from the library, for good (admin); the server asks for "item" in a header. */
suspend fun Api.deleteTitle(id: String) {
    call("DELETE", "/api/v1/admin/items/${esc(id)}", null, reader = String.serializer(), extra = mapOf("X-Confirm-Delete" to "item"))
}

/** The server wants the caller's password again: what was asked lets somebody administer it. */
const val PASSWORD_REQUIRED = "password_required"

suspend fun Api.invitations(): Page<Invitation> = get("/api/v1/invitations", Page.serializer(Invitation.serializer()))

/**
 * The code and address are given only here, once. [password]: the caller's own, which a server asks for an administrator
 * ([PASSWORD_REQUIRED]); one older than that refuses the field, so it goes only when asked.
 */
suspend fun Api.invite(role: String, password: String? = null): Invitation =
    call("POST", "/api/v1/invitations", Wire.encodeToString(InvitationRequest.serializer(), InvitationRequest(role, password = password)), Invitation.serializer())!!

suspend fun Api.revokeInvitation(id: String) {
    send("DELETE", "/api/v1/invitations/${esc(id)}")
}

suspend fun Api.myDevices(): List<Device> = get("/api/v1/me/devices", ListSerializer(Device.serializer()))

suspend fun Api.revokeDevice(id: String) {
    send("DELETE", "/api/v1/me/devices/${esc(id)}")
}

/** An administrator signed in by quick code gets their rights back. */
suspend fun Api.confirmPassword(password: String) {
    send("POST", "/api/v1/auth/confirm-password", Wire.encodeToString(PasswordConfirm.serializer(), PasswordConfirm(password)))
}

suspend fun Api.downloads(): List<Download> = get("/api/v1/downloads", ListSerializer(Download.serializer()))

/** The download as the server created it. */
suspend fun Api.addDownload(r: DownloadRequest): Download =
    call("POST", "/api/v1/downloads", Wire.encodeToString(DownloadRequest.serializer(), r), Download.serializer())!!

suspend fun Api.pauseDownload(id: String, pause: Boolean) {
    send("PATCH", "/api/v1/downloads/${esc(id)}", Wire.encodeToString(DownloadAction.serializer(), DownloadAction(if (pause) "pause" else "resume")))
}

/** Says what a download waiting with needs_choice is: [kind] "movie" or "series", [tmdb] optional; it resumes. */
suspend fun Api.classifyDownload(id: String, kind: String, tmdb: String = "") {
    send("PATCH", "/api/v1/downloads/${esc(id)}", Wire.encodeToString(DownloadClassify.serializer(), DownloadClassify(kind = kind, tmdb = tmdb.trim())))
}

/** Names the album of a download waiting with needs_album; an empty artist is « Artiste inconnu ». It resumes. */
suspend fun Api.classifyAlbum(id: String, artist: String, album: String) {
    send(
        "PATCH", "/api/v1/downloads/${esc(id)}",
        Wire.encodeToString(DownloadClassify.serializer(), DownloadClassify(kind = "music", artist = artist.trim(), album = album.trim())),
    )
}

suspend fun Api.removeDownload(id: String) {
    send("DELETE", "/api/v1/downloads/${esc(id)}")
}

/* Notifications (ADR 0034) */

/** Something to hear of: a kind and its parameters; the app writes the words. An unknown kind stays silent. */
@Serializable
data class Notification(val id: String, val kind: String = "", val params: Map<String, String> = emptyMap(), val at: String = "")

@Serializable
data class NotificationPage(val items: List<Notification> = emptyList())

@Serializable
internal data class PushRegistration(val handle: String, val key: String)

/**
 * Where this phone's pushes go (ADR 0034): the relay's [handle] for it, and the phone's own 32-byte [key] (base64)
 * the server encrypts with. Refused with `push_disabled` by a server that sends none.
 */
suspend fun Api.registerPush(handle: String, key: String) =
    send("PUT", "/api/v1/me/devices/current/push", Wire.encodeToString(PushRegistration.serializer(), PushRegistration(handle, key)))

/** This device no longer wants pushes (sign-out). */
suspend fun Api.unregisterPush() = send("DELETE", "/api/v1/me/devices/current/push")

/** Newest first, after the notification [after] (null: the newest ones). */
suspend fun Api.notifications(after: String? = null, limit: Int = 50): List<Notification> =
    get("/api/v1/me/notifications?limit=$limit" + (after?.let { "&after=${esc(it)}" } ?: ""), NotificationPage.serializer()).items
