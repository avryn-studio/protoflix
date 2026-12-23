package dev.protoflix.core.offline

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.OfflineProgress
import dev.protoflix.core.api.OfflineRequest
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.askOffline
import dev.protoflix.core.api.offlineCopy
import dev.protoflix.core.api.offlineFileUrl
import dev.protoflix.core.api.offlineTicketUrl
import dev.protoflix.core.api.removeOffline
import dev.protoflix.core.api.sendOfflineProgress
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlin.time.ExperimentalTime
import kotlin.time.Instant

/**
 * The platform's side of keeping files: Android's download manager, which resumes on its own, works while the app is
 * closed and shows its progress in the notifications.
 */
interface Keeper {
    /**
     * Starts fetching [url] into a file named [name]; the system's id of the fetch. [token]: the session's, for a
     * server too old to give an address that opens this file alone; null otherwise.
     */
    fun fetch(url: String, token: String?, name: String, title: String): Long

    fun status(fetch: Long): Fetch

    /** Stops a fetch and drops what it wrote. */
    fun cancel(fetch: Long)

    fun delete(path: String)

    /** The address the player reads a kept file from. */
    fun playable(path: String): String

    /**
     * Hands a kept file to another app of the device, at the person's choice: what is downloaded is theirs to play
     * where they like (the owner's decision, security audit V1, 1.12). False where nothing can open it.
     */
    fun openWith(path: String, title: String): Boolean = false
}

sealed interface Fetch {
    /**
     * [total] is 0 until the server has said. [waiting] says why it does not move, when it does not: `wifi` (the
     * system keeps large files for Wi-Fi), `wifi_only` (the person asked for Wi-Fi), `network`, `retry` (after a cut),
     * `queued`.
     */
    data class Running(val done: Long, val total: Long, val waiting: String? = null) : Fetch
    data class Done(val path: String) : Fetch
    data object Failed : Fetch
    /** The system no longer knows of it: removed from its list by hand. */
    data object Gone : Fetch
}

/**
 * A title kept on the device. [state]: `preparing` while the server converts, `fetching`, `kept`, `failed`. What was
 * watched since is in [positionMs], [completed] and [watchedAt]; [unsent] until the server has it.
 */
@Serializable
data class Kept(
    val copyId: String,
    val itemId: String,
    val server: String,
    val account: String,
    val title: String,
    val kind: String,
    /** An episode's series, and its line: "Saison 1 · Épisode 3", written in the viewer's words when it was kept. */
    val seriesId: String? = null,
    val seriesTitle: String? = null,
    val episodeLine: String? = null,
    /** A picture's address on the server; the image cache keeps it for when there is no network. */
    val image: String? = null,
    val durationMs: Long = 0,
    val quality: String = "original",
    /** The file's container as the server said when asked: mp4 for a conversion, the file's own otherwise. */
    val container: String = "mp4",
    val state: String = PREPARING,
    val serverProgress: Double? = null,
    val fetch: Long? = null,
    val done: Long = 0,
    val sizeBytes: Long = 0,
    val path: String? = null,
    val failure: String? = null,
    /** Why a fetch does not move, as the system says (see [Fetch.Running]). */
    val waiting: String? = null,
    /** Fetches started again after a failure: a refused token, the server restarting. */
    val retries: Int = 0,
    val positionMs: Long = 0,
    val completed: Boolean = false,
    val watchedAt: Long = 0,
    val unsent: Boolean = false,
) {
    companion object {
        const val PREPARING = "preparing"
        const val FETCHING = "fetching"
        const val KEPT = "kept"
        const val FAILED = "failed"
    }
}

/** What a title is, as it is kept: the screens fill it in from what they show. */
data class KeptTitle(
    val itemId: String,
    val title: String,
    val kind: String,
    val seriesId: String? = null,
    val seriesTitle: String? = null,
    val episodeLine: String? = null,
    val image: String? = null,
    val durationMs: Long = 0,
    /** The original file's size (the version the server copies, its first), shown when choosing; 0: unknown. */
    val originalBytes: Long = 0,
)

/**
 * The titles kept on this device, for every account and server that kept some; each sees only its own. Saved as JSON
 * through [load] and [save] (the app's settings), so that it survives without a network.
 */
class Shelf(
    private val load: () -> String?,
    private val save: (String) -> Unit,
    private val keeper: Keeper,
    private val now: () -> Long,
) {
    private val lock = Mutex()

    /** Copies removed here while the server could not be told: it is told on the next return of the network. */
    private var forget: List<Pending> = emptyList()
    private val state = MutableStateFlow(read())
    val items: StateFlow<List<Kept>> = state.asStateFlow()

    @Serializable
    private data class Pending(val server: String, val account: String, val copyId: String)

    @Serializable
    private data class Saved(val items: List<Kept> = emptyList(), val forget: List<Pending> = emptyList())

    private fun read(): List<Kept> {
        val text = load() ?: return emptyList()
        val saved = runCatching { Wire.decodeFromString(Saved.serializer(), text) }.getOrNull() ?: return emptyList()
        forget = saved.forget
        return saved.items
    }

    private fun write(items: List<Kept>) {
        state.value = items
        save(Wire.encodeToString(Saved.serializer(), Saved(items, forget)))
    }

    private fun update(copyId: String, f: (Kept) -> Kept) = write(state.value.map { if (it.copyId == copyId) f(it) else it })

    fun of(server: String, account: String): List<Kept> = state.value.filter { it.server == server && it.account == account }

    fun find(copyId: String): Kept? = state.value.firstOrNull { it.copyId == copyId }

    /** Asks the server for a copy of [t] and keeps it here; it is fetched once the server has it ready. */
    suspend fun keep(api: Api, token: String, account: String, t: KeptTitle, quality: String, caps: Capabilities): Kept {
        val copy = api.askOffline(OfflineRequest(t.itemId, quality, caps))
        val kept = lock.withLock {
            val existing = state.value.firstOrNull { it.copyId == copy.id }
            if (existing != null && existing.state != Kept.FAILED) return existing
            val k = Kept(
                copyId = copy.id, itemId = t.itemId, server = api.baseUrl, account = account, title = t.title, kind = t.kind,
                seriesId = t.seriesId, seriesTitle = t.seriesTitle, episodeLine = t.episodeLine, image = t.image,
                durationMs = t.durationMs, quality = copy.quality, container = copy.container.ifEmpty { "mp4" }, sizeBytes = copy.size_bytes,
                state = if (copy.state == "failed") Kept.FAILED else Kept.PREPARING, serverProgress = copy.progress,
                failure = copy.error,
            )
            write(state.value.filterNot { it.copyId == copy.id } + k)
            k
        }
        advance(api, token, account)
        return find(kept.copyId) ?: kept
    }

    /**
     * Moves every copy of this account a step on: a conversion that ended starts its fetch, a fetch that ended is kept;
     * what was watched without a network and the copies removed meanwhile go to the server. [api] null: no network
     * session, only the fetches are looked at.
     */
    suspend fun advance(api: Api?, token: String?, account: String?) = lock.withLock {
        for (k in state.value) {
            if (k.state != Kept.FETCHING) continue
            // Off the main thread: the system's database is asked, and a finished file may be moved.
            when (val f = k.fetch?.let { withContext(Dispatchers.Default) { keeper.status(it) } } ?: Fetch.Gone) {
                is Fetch.Running -> update(k.copyId) { it.copy(done = f.done, sizeBytes = if (f.total > 0) f.total else it.sizeBytes, waiting = f.waiting) }
                is Fetch.Done -> update(k.copyId) { it.copy(state = Kept.KEPT, path = f.path, done = it.sizeBytes, fetch = null, waiting = null) }
                // Twice, the fetch starts again with the session's current token, as soon as the server answers.
                Fetch.Failed, Fetch.Gone -> update(k.copyId) {
                    k.fetch?.let { keeper.cancel(it) }
                    if (it.retries < MAX_RETRIES) it.copy(state = Kept.PREPARING, fetch = null, waiting = null, retries = it.retries + 1)
                    else it.copy(state = Kept.FAILED, failure = "fetch_failed", fetch = null, waiting = null)
                }
            }
        }
        if (api == null || token == null || account == null) return@withLock
        val server = api.baseUrl
        for (k in state.value) {
            if (k.server != server || k.account != account || k.state != Kept.PREPARING) continue
            val copy = try {
                api.offlineCopy(k.copyId)
            } catch (e: ApiError) {
                if (e.status == 404) update(k.copyId) { it.copy(state = Kept.FAILED, failure = "gone") }
                continue
            }
            when (copy.state) {
                "ready" -> {
                    // The copy's id names its file: only an id that cannot climb out of the folder.
                    if (!SAFE_ID.matches(k.copyId)) {
                        update(k.copyId) { it.copy(state = Kept.FAILED, failure = "bad_copy_id") }
                        continue
                    }
                    val name = k.copyId + "." + extension(k.container)
                    val ticket = try {
                        api.offlineTicketUrl(k.copyId)
                    } catch (_: ApiError) {
                        continue // Asked again at the next look.
                    }
                    val fetch = try {
                        withContext(Dispatchers.Default) {
                            keeper.fetch(ticket ?: api.offlineFileUrl(k.copyId), token.takeIf { ticket == null }, name, listOfNotNull(k.seriesTitle, k.title).joinToString(" · "))
                        }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        // No storage to write to (removed, full): this copy waits, the others go on.
                        update(k.copyId) { it.copy(state = Kept.FAILED, failure = "storage") }
                        continue
                    }
                    update(k.copyId) { it.copy(state = Kept.FETCHING, fetch = fetch, sizeBytes = copy.size_bytes, serverProgress = null) }
                }
                "failed" -> update(k.copyId) { it.copy(state = Kept.FAILED, failure = copy.error ?: "conversion_failed") }
                else -> update(k.copyId) { it.copy(serverProgress = copy.progress) }
            }
        }
        sendProgress(api, account)
        val mine = forget.filter { it.server == server && it.account == account }
        for (p in mine) {
            val told = try {
                api.removeOffline(p.copyId); true
            } catch (e: ApiError) {
                e.status == 404
            }
            if (told) {
                forget = forget - p
                write(state.value)
            }
        }
    }

    @OptIn(ExperimentalTime::class)
    private suspend fun sendProgress(api: Api, account: String) {
        val unsent = state.value.filter { it.server == api.baseUrl && it.account == account && it.unsent }
        if (unsent.isEmpty()) return
        api.sendOfflineProgress(unsent.map {
            OfflineProgress(it.itemId, it.positionMs, it.durationMs, it.completed, Instant.fromEpochMilliseconds(it.watchedAt).toString())
        })
        // Only what was sent: a playback may have moved on meanwhile.
        write(state.value.map { k -> if (unsent.any { it.copyId == k.copyId && it.watchedAt == k.watchedAt }) k.copy(unsent = false) else k })
    }

    /** What was just watched of a kept title, to send when the network is back. */
    fun watched(copyId: String, positionMs: Long, durationMs: Long, completed: Boolean) {
        update(copyId) {
            it.copy(positionMs = positionMs, durationMs = if (durationMs > 0) durationMs else it.durationMs, completed = completed,
                watchedAt = now(), unsent = true)
        }
    }

    /** Removes a copy from the device, and from the server when it can be reached; else on the next return of the network. */
    suspend fun remove(api: Api?, copyId: String) {
        val k = lock.withLock {
            val k = find(copyId) ?: return
            k.fetch?.let { keeper.cancel(it) }
            k.path?.let { keeper.delete(it) }
            forget = forget + Pending(k.server, k.account, k.copyId)
            write(state.value.filterNot { it.copyId == copyId })
            k
        }
        if (api != null && api.baseUrl == k.server) {
            val told = try {
                api.removeOffline(copyId); true
            } catch (e: ApiError) {
                e.status == 404
            } catch (_: Exception) {
                false
            }
            if (told) lock.withLock {
                forget = forget.filterNot { it.copyId == copyId }
                write(state.value)
            }
        }
    }

    /**
     * The same server answers at another address, [to]: its copies go with it, for every account. Left under the old
     * one, they would no longer be shown, and [dropOthers] would delete them. A fetch under way starts again: its
     * address, held by the system, is the old one.
     */
    suspend fun follow(from: String, to: String) = lock.withLock {
        if (from == to) return@withLock
        forget = forget.map { if (it.server == from) it.copy(server = to) else it }
        write(state.value.map { k ->
            if (k.server != from) return@map k
            if (k.state == Kept.FETCHING) k.fetch?.let { runCatching { keeper.cancel(it) } }
            if (k.state == Kept.FETCHING) k.copy(server = to, state = Kept.PREPARING, fetch = null, waiting = null) else k.copy(server = to)
        })
    }

    /** Every copy kept from [server], for every account: the person left that server. The server keeps its own. */
    suspend fun drop(server: String) = lock.withLock {
        val gone = state.value.filter { it.server == server }
        for (k in gone) {
            k.fetch?.let { runCatching { keeper.cancel(it) } }
            k.path?.let { runCatching { keeper.delete(it) } }
        }
        forget = forget.filterNot { it.server == server }
        write(state.value.filterNot { it.server == server })
    }

    /**
     * The copies kept here for anyone but [account] of [server]: another account, signed out or gone from the server,
     * or a server left with its copies kept. This account never sees them; only their number and size are shown.
     */
    fun others(server: String?, account: String?): List<Kept> = state.value.filter { it.server != server || it.account != account }

    /**
     * Removes [others] from the device (security audit V1, zone 11): files of an account deleted or signed out, which
     * nothing else would ever show or remove. The servers are not told, having no session of theirs: each keeps its own.
     */
    suspend fun dropOthers(server: String?, account: String?) = lock.withLock {
        val gone = state.value.filter { it.server != server || it.account != account }
        for (k in gone) {
            k.fetch?.let { runCatching { keeper.cancel(it) } }
            k.path?.let { runCatching { keeper.delete(it) } }
        }
        forget = forget.filter { it.server == server && it.account == account }
        write(state.value - gone.toSet())
    }

    /** The address the player reads [k] from; null until it is all here. */
    fun playable(k: Kept): String? = k.path?.takeIf { k.state == Kept.KEPT }?.let { keeper.playable(it) }

    private companion object {
        const val MAX_RETRIES = 2
        val SAFE_ID = Regex("[A-Za-z0-9_-]{1,64}")
    }

    private fun extension(container: String) = when (container) {
        "matroska", "mkv" -> "mkv"
        "webm" -> "webm"
        else -> "mp4"
    }
}
