package dev.protoflix.core.backup

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Photo
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.dropUpload
import dev.protoflix.core.api.openUpload
import dev.protoflix.core.api.photoPiece
import dev.protoflix.core.api.sendPiece
import dev.protoflix.core.api.uploadOffset
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable

/*
 * The phone's new photos, copied to the account's own space (ADR 0018). One way only: nothing here can change or
 * remove a photo of the phone ([PhotoSource] has no such word), and a photo deleted on the server is not sent again.
 *
 * Never the same photo twice, by three means:
 * - the phone's log ([BackupLog]) says what was sent;
 * - what the log does not know (the app reinstalled, the phone's media indexed anew, a photo sent from the web or
 *   from another phone, an upload whose last answer was lost) is compared with the photos of the space: same size,
 *   then same bytes at the start, in the middle and at the end;
 * - an upload cut on the way goes on where the server stands instead of starting again.
 */

/** What the person chose, for one account on this phone. Off until they turn it on. */
@Serializable
data class BackupPlan(
    val on: Boolean = false,
    /** The albums' ids, as the phone names them. Nothing outside them is ever read. */
    val albums: Set<String> = emptySet(),
    val wifiOnly: Boolean = true,
    /** When it was turned on (seconds): photos that came to the phone from then on are the new ones. */
    val since: Long = 0,
    /** The photos already on the phone too. */
    val older: Boolean = false,
) {
    fun takes(s: Shot) = s.album in albums && (older || s.added >= since)
}

/** An album of the phone (a folder of pictures): the camera, the screenshots… */
data class DeviceAlbum(val id: String, val name: String, val count: Int, val camera: Boolean = false)

/** A photo of the phone. */
data class Shot(
    val id: String,
    val album: String,
    val name: String,
    val mime: String,
    val size: Long,
    /** Seconds: when the file last changed, and when it came to the phone. */
    val modified: Long,
    val added: Long,
) {
    /** Names this photo as it is now: edited, it is another. */
    val key: String get() = "$id-$size-$modified"
}

/** The phone's photos, read only. */
interface PhotoSource {
    suspend fun albums(): List<DeviceAlbum>
    suspend fun shots(albums: Set<String>): List<Shot>

    /** Null when the photo is gone or may no longer be read. */
    suspend fun open(shot: Shot): PhotoFile?
}

interface PhotoFile : AutoCloseable {
    val size: Long

    /** [length] bytes from [offset]; fewer means the photo ended there, or could not be read (never an exception). */
    suspend fun read(offset: Long, length: Int): ByteArray
}

/** Lines kept on the phone, one account's, only ever added to: a stop in the middle loses the last one at worst. */
interface BackupLog {
    fun read(): List<String>
    fun add(line: String)
}

/** Why a copy stopped before its end. [retry]: it may pass by itself in a moment. */
enum class BackupStop(val retry: Boolean = false) {
    NETWORK(retry = true),
    SERVER(retry = true),
    QUOTA,
    SERVER_FULL,
    NO_SPACE,
    SIGNED_OUT,
    NO_ACCESS,
    WIFI,
}

/** Where the backup stands, for the screen. */
@Serializable
data class BackupStatus(
    val running: Boolean = false,
    /** Of the photos found to copy in this run. */
    val done: Int = 0,
    val total: Int = 0,
    val name: String = "",
    val fraction: Float = 0f,
    val stop: BackupStop? = null,
    /** When a run last went to its end (milliseconds), and how many photos of this phone are in the space. */
    val endedAt: Long = 0,
    val saved: Int = 0,
    /** Photos the server refused (their names), and those of a kind it does not take. */
    val refused: List<String> = emptyList(),
    val unsupported: Int = 0,
)

/** What the log says, read once a run. */
internal class LogState(lines: List<String>) {
    val saved = mutableSetOf<String>()
    val refused = mutableMapOf<String, String>()

    /** The upload under way: the photo's key, and the server's id of it. */
    var open: Pair<String, String>? = null

    init {
        for (line in lines) {
            val p = line.split(' ', limit = 3)
            when {
                p[0] == SAVED && p.size == 2 -> { saved += p[1]; closes(p[1]) }
                p[0] == REFUSED && p.size == 3 -> { refused[p[1]] = p[2]; closes(p[1]) }
                p[0] == OPEN && p.size == 3 -> open = p[1] to p[2]
                p[0] == DROPPED -> open = null
            }
        }
    }

    private fun closes(key: String) {
        if (open?.first == key) open = null
    }

    companion object {
        const val SAVED = "s"
        const val REFUSED = "r"
        const val OPEN = "o"
        const val DROPPED = "x"
    }
}

/**
 * One account's backup. [may] is asked before each piece leaves: null to go on, else why to stop (no more Wi-Fi).
 * [now] is in milliseconds.
 */
class PhotoBackup(
    private val api: Api,
    private val source: PhotoSource,
    private val log: BackupLog,
    private val may: () -> BackupStop?,
    private val now: () -> Long,
    private val show: (BackupStatus) -> Unit = {},
) {
    private class Stopped(val why: BackupStop) : Exception()
    private class Unreadable : Exception()
    private class Refused(val code: String) : Exception()

    /** The server's photos by size, and those this run sent: read when first needed, again when it may have changed. */
    private var known: MutableMap<Long, MutableList<Candidate>>? = null

    private sealed interface Candidate {
        class Remote(val photo: Photo) : Candidate
        class Local(val shot: Shot) : Candidate
    }

    /** Copies what is new under [plan]; [before] is what the screen showed last. */
    suspend fun run(plan: BackupPlan, before: BackupStatus = BackupStatus()): BackupStatus {
        val state = LogState(log.read())
        var status = before.copy(running = true, done = 0, total = 0, name = "", fraction = 0f, stop = null, saved = state.saved.size, refused = state.refused.values.toList())
        fun tell(s: BackupStatus) { status = s; show(s) }
        try {
            if (!plan.on) return status.copy(running = false).also(::tell)
            val chosen = source.shots(plan.albums).filter(plan::takes).filter { it.key !in state.saved && it.key !in state.refused }
            val (fit, other) = chosen.partition { uploadName(it) != null }
            // The one cut on the way first, then the oldest: what is there is always the whole past up to a point.
            val shots = fit.sortedWith(compareBy({ it.key != state.open?.first }, { it.added }, { it.id }))
            tell(status.copy(total = shots.size, unsupported = other.size))
            state.open?.let { (key, id) ->
                // Its photo is gone from the phone, edited, or no longer chosen: the room it holds is given back.
                if (shots.none { it.key == key }) { drop(id); log.add(LogState.DROPPED); state.open = null }
            }
            for (shot in shots) {
                tell(status.copy(name = shot.name, fraction = 0f))
                try {
                    if (copy(shot, state) { tell(status.copy(fraction = it)) }) {
                        log.add("${LogState.SAVED} ${shot.key}")
                        state.saved += shot.key
                        known?.getOrPut(shot.size) { mutableListOf() }?.add(Candidate.Local(shot))
                    }
                } catch (e: Refused) {
                    log.add("${LogState.REFUSED} ${shot.key} ${shot.name.replace('\n', ' ').ifBlank { e.code }}")
                    state.refused[shot.key] = shot.name
                }
                tell(status.copy(done = status.done + 1, saved = state.saved.size, refused = state.refused.values.toList()))
            }
            tell(status.copy(running = false, name = "", endedAt = now()))
        } catch (_: Gone) {
            tell(status.copy(running = false, name = "", stop = BackupStop.SERVER)) // a server without private spaces
        } catch (e: Stopped) {
            tell(status.copy(running = false, name = "", stop = e.why))
        }
        return status
    }

    /** Sends one photo, unless the space has it already; false when it could not be read (tried again next time). */
    private suspend fun copy(shot: Shot, state: LogState, progress: (Float) -> Unit): Boolean {
        val file = source.open(shot) ?: return false
        try {
            file.use {
                if (file.size <= 0) return false
                var id = state.open?.takeIf { it.first == shot.key }?.second
                // Twice at most: an upload the server no longer knows either ended (its answer was lost) or expired.
                repeat(ROUNDS) {
                    if (id == null) {
                        if (alreadyThere(file)) return true
                        id = asked { api.openUpload(uploadName(shot)!!, file.size) }.id
                        state.open = shot.key to id
                        log.add("${LogState.OPEN} ${shot.key} $id")
                    }
                    if (send(id, file, progress)) return true
                    id = null
                    known = null
                }
                throw Stopped(BackupStop.SERVER)
            }
        } catch (_: Unreadable) {
            state.open?.takeIf { it.first == shot.key }?.let { drop(it.second); log.add(LogState.DROPPED); state.open = null }
            return false
        }
    }

    /** Sends [file] from where the server stands to its end; false when the server does not know this upload any more. */
    private suspend fun send(id: String, file: PhotoFile, progress: (Float) -> Unit): Boolean {
        var offset = -1L // asked of the server first, and again after anything unexpected
        var failures = 0
        while (true) {
            may()?.let { throw Stopped(it) }
            try {
                if (offset < 0) {
                    val (at, length) = api.uploadOffset(id)
                    if (length != file.size) { drop(id); return false }
                    offset = at
                }
                // Everything arrived but the end was not said: an empty piece makes the server finish.
                val length = minOf(PIECE, file.size - offset).toInt()
                val piece = if (length > 0) file.read(offset, length) else ByteArray(0)
                if (piece.size != length) throw Unreadable()
                val step = api.sendPiece(id, offset, piece)
                offset = step.offset
                failures = 0
                progress((offset.toDouble() / file.size).toFloat().coerceIn(0f, 1f))
                if (step.complete) return true
            } catch (e: ApiError) {
                if (e.status == 404) return false
                val again = e.status >= 500 && e.status != 507 || e.code == "upload_busy" || e.code == "upload_offset_mismatch"
                if (!again || ++failures > TRIES) throw verdict(e)
                offset = -1
                delay(pause(failures))
            } catch (e: Unreachable) {
                if (++failures > TRIES) throw Stopped(BackupStop.NETWORK)
                offset = -1
                delay(pause(failures))
            }
        }
    }

    /** Whether the space holds this very photo: same size, and same bytes in three places. */
    private suspend fun alreadyThere(file: PhotoFile): Boolean {
        val all = known ?: asked { readKnown() }.also { known = it }
        val same = all[file.size] ?: return false
        return same.any { c ->
            when (c) {
                is Candidate.Remote -> alike(file) { offset, length ->
                    try {
                        asked { api.photoPiece(c.photo, offset, length) }
                    } catch (_: Gone) {
                        null
                    }
                }
                is Candidate.Local -> source.open(c.shot)?.use { o -> alike(file) { offset, length -> o.read(offset, length) } } == true
            }
        }
    }

    private suspend fun alike(file: PhotoFile, other: suspend (Long, Int) -> ByteArray?): Boolean {
        for (offset in listOf(0L, (file.size - SAMPLE) / 2, file.size - SAMPLE).map { it.coerceAtLeast(0) }.distinct()) {
            val length = minOf(SAMPLE.toLong(), file.size - offset).toInt()
            val mine = file.read(offset, length)
            if (mine.size != length) throw Unreadable()
            if (!mine.contentEquals(other(offset, length))) return false
        }
        return true
    }

    private suspend fun readKnown(): MutableMap<Long, MutableList<Candidate>> {
        val out = mutableMapOf<Long, MutableList<Candidate>>()
        var cursor: String? = null
        do {
            val page = api.photos(cursor, limit = 200)
            for (p in page.items) out.getOrPut(p.size_bytes) { mutableListOf() }.add(Candidate.Remote(p))
            cursor = page.next_cursor
        } while (cursor != null && page.items.isNotEmpty())
        return out
    }

    /** An upload given up. The server forgets it by itself after a week if it cannot hear it now. */
    private suspend fun drop(id: String) {
        try {
            api.dropUpload(id)
        } catch (_: ApiError) {
        } catch (_: Unreachable) {
        }
    }

    private class Gone : Exception()

    /** A question to the server, asked again when the network or the server stumbles. */
    private suspend fun <T> asked(ask: suspend () -> T): T {
        var failures = 0
        while (true) {
            may()?.let { throw Stopped(it) }
            try {
                return ask()
            } catch (e: ApiError) {
                if (e.status == 404) throw Gone()
                if (e.status < 500 || e.status == 507 || ++failures > TRIES) throw verdict(e)
            } catch (e: Unreachable) {
                if (++failures > TRIES) throw Stopped(BackupStop.NETWORK)
            }
            delay(pause(failures))
        }
    }

    /**
     * What a refusal means: this photo alone ([Refused], never sent again), or the whole copy. Only the server's own
     * codes condemn a photo: a proxy's 413 says something of the proxy.
     */
    private fun verdict(e: ApiError): Exception = when (e.code) {
        "not_media", "photo_too_large", "unsupported_media_type", "validation_failed" -> Refused(e.code)
        "quota_exceeded" -> Stopped(BackupStop.QUOTA)
        "storage_full" -> Stopped(BackupStop.SERVER_FULL)
        "private_library_disabled" -> Stopped(BackupStop.NO_SPACE)
        else -> Stopped(if (e.status == 401) BackupStop.SIGNED_OUT else BackupStop.SERVER)
    }

    companion object {
        /** Small on purpose: what is under way when the Wi-Fi goes is lost, and no more than this. */
        const val PIECE = 1L shl 20
        const val SAMPLE = 64 * 1024
        private const val TRIES = 4
        private const val ROUNDS = 2

        private fun pause(failures: Int) = 1000L shl (failures - 1)

        private val EXTENSIONS = mapOf(
            "image/jpeg" to listOf("jpg", "jpeg"), "image/png" to listOf("png"), "image/gif" to listOf("gif"),
            "image/webp" to listOf("webp"), "image/heic" to listOf("heic", "heif"), "image/heif" to listOf("heic", "heif"),
        )

        /** The name a photo is sent under: the server goes by the extension first. Null for a kind it does not take. */
        fun uploadName(s: Shot): String? {
            val fits = EXTENSIONS[s.mime.lowercase()] ?: return null
            val name = s.name.ifBlank { "photo-${s.id}" }
            return if (name.substringAfterLast('.', "").lowercase() in fits) name else "$name.${fits.first()}"
        }
    }
}
