package dev.protoflix.core.api

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

/**
 * The server's music queue as a player drives it (ADR 0057, contract of the clients): the client plays at once what
 * it holds, then says what it played; the server's answer prevails, without cutting the song that plays. Reports go
 * out in order, in one batch when the network was missing; only the answer to the last one counts.
 *
 * Platform-free: the player says what happened ([step], [previous], [position]) and is told what to play ([onPlay]).
 */
/**
 * What an event of the queue asks: [Newer] read it again, [MovedAway] the music went to another device,
 * [Transferred] another device sent its music here (read it again, and play from its song and position).
 */
enum class QueueChange { None, Newer, MovedAway, Transferred }

class ServerQueue(
    private val api: Api,
    private val scope: CoroutineScope,
    /** The time of a report, ISO 8601. */
    private val now: () -> String,
) {
    private val _queue = MutableStateFlow<PlayQueue?>(null)
    /** The queue as last known: what the player shows (settings, reason, « J'aime »). Null once left. */
    val queue: StateFlow<PlayQueue?> = _queue.asStateFlow()

    /** The song of the queue that plays now. */
    private var heard: PlayQueueItem? = null

    /** The id, in the queue, of the song that plays now. */
    val playing: String? get() = heard?.id

    /** Whether [item] is the song that plays now: ids start again at « 1 » in each new queue, so the song is compared too. */
    fun isPlaying(item: PlayQueueItem?): Boolean = item != null && heard?.let { it.sameSong(item) } == true

    /** The server's answer moved the song to play (a song gone, another device's change): play this one. */
    var onPlay: (PlayQueueItem) -> Unit = {}

    /** Reports not yet taken by the server, in order: sent with the next one. */
    private val pending = ArrayList<PlayReport>()
    private var sent = 0

    /**
     * Starts [kind] [id] on this device's queue (see [startPlayQueue]); the first song that can be heard, or null
     * when none: the caller then plays as before. Throws what the server says.
     */
    suspend fun start(kind: String, id: String, start: String? = null, song: PlaySong? = null, shuffle: Boolean? = null): PlayQueueItem? {
        val q = api.startPlayQueue(kind, id, start, song, shuffle)
        val first = q.current?.takeIf { it.unavailable == null } ?: q.next ?: return null
        pending.clear()
        sent++
        _queue.value = if (first.id == q.current?.id) q else q.copy(previous = q.current, current = first, upcoming = q.upcoming.dropWhile { it.id != first.id }.drop(1))
        heard = first
        return first
    }

    /**
     * This device's queue [fresh] as the server holds it (another device's « Écouter sur… », or the queue left here
     * before): the song to play, at [PlayQueue.position_ms], or null when there is none to hear.
     */
    fun resume(fresh: PlayQueue): PlayQueueItem? {
        val cur = fresh.current?.takeIf { !fresh.ended && it.unavailable == null } ?: return null
        pending.clear()
        sent++
        _queue.value = fresh
        heard = cur
        return cur
    }

    /** Whether a song follows the one playing, as far as this device knows; the server's answer may still bring the radio. */
    fun hasNext(): Boolean = _queue.value?.next != null

    /**
     * The song after the one playing, for [reason] `ended` or `skipped`, [playedMs] into it: the song to play now, or
     * null when nothing is held (the music waits at the end; the server's answer may bring more, told by [onPlay]).
     */
    fun step(reason: String, playedMs: Long, from: PlayQueueItem? = null): PlayQueueItem? {
        val q = _queue.value ?: return null
        val cur = from ?: q.current
        val upcoming = q.upcoming.dropWhile { it.id == cur?.id }
        val next = upcoming.firstOrNull { it.unavailable == null }
        if (next != null) {
            _queue.value = q.copy(previous = cur, current = next, upcoming = upcoming.dropWhile { it.id != next.id }.drop(1))
            heard = next
        } else {
            heard = null
        }
        if (cur != null) report(PlayReport(cur.id, reason, playedMs, now(), next?.id))
        return next
    }

    /**
     * The song [itemId], chosen among those yet to come: the one to play now, those before it being left behind; null
     * when it is not there, or cannot be heard.
     */
    fun jump(itemId: String, playedMs: Long): PlayQueueItem? {
        val q = _queue.value ?: return null
        val to = q.upcoming.firstOrNull { it.id == itemId && it.unavailable == null } ?: return null
        val cur = q.current
        _queue.value = q.copy(previous = cur, current = to, upcoming = q.upcoming.dropWhile { it.id != itemId }.drop(1))
        heard = to
        if (cur != null) report(PlayReport(cur.id, "jump", playedMs, now(), to.id))
        return to
    }

    /** Puts these songs of the library right after the one playing ([next]), or after those already added by hand. */
    suspend fun add(trackIds: List<String>, next: Boolean) = adopt(api.queueTracks(trackIds, next))

    /** The song before, asked within the first 3 seconds of this one: the one to play, or null when there is none. */
    fun previous(playedMs: Long): PlayQueueItem? {
        val q = _queue.value ?: return null
        val prev = q.previous ?: return null
        val cur = q.current
        _queue.value = q.copy(previous = null, current = prev, upcoming = listOfNotNull(cur) + q.upcoming)
        heard = prev
        if (cur != null) report(PlayReport(cur.id, "previous", playedMs, now(), prev.id))
        return prev
    }

    /** Where the song is: every 10 s at most while it plays, at a pause, and before leaving. */
    fun position(ms: Long) {
        val item = playing ?: return
        if (_queue.value == null) return
        scope.launch { runCatching { api.playQueuePosition(item, ms) } }
    }

    /** Autoplay, shuffle or repeat (`off`, `all`, `one`): shown at once, kept by the server. */
    fun set(autoplay: Boolean? = null, shuffle: Boolean? = null, repeat: String? = null) {
        val q = _queue.value ?: return
        _queue.value = q.copy(settings = q.settings.copy(
            autoplay = autoplay ?: q.settings.autoplay, shuffle = shuffle ?: q.settings.shuffle, repeat = repeat ?: q.settings.repeat,
        ))
        val n = ++sent
        scope.launch {
            val next = runCatching { api.setPlayQueue(autoplay, shuffle, repeat) }.getOrNull() ?: return@launch
            if (n == sent && _queue.value != null && isPlaying(next.current)) _queue.value = next
        }
    }

    /** Takes a song yet to come out of the queue. */
    fun remove(itemId: String) = change({ q -> q.copy(upcoming = q.upcoming.filterNot { it.id == itemId }) }) { v -> api.removeFromQueue(itemId, v) }

    /** Moves a song yet to come one place up ([by] -1) or down (1). */
    fun move(itemId: String, by: Int) {
        val q = _queue.value ?: return
        val ids = q.upcoming.map { it.id }.toMutableList()
        val at = ids.indexOf(itemId)
        val to = at + by
        if (at < 0 || to !in ids.indices) return
        ids.removeAt(at)
        ids.add(to, itemId)
        val byId = q.upcoming.associateBy { it.id }
        change({ it.copy(upcoming = ids.mapNotNull(byId::get)) }) { v -> api.orderQueue(ids, v) }
    }

    /** Empties what comes after the song playing. */
    fun clear() = change({ it.copy(upcoming = emptyList()) }) { v -> api.clearUpcoming(v) }

    /**
     * A change of the queue: shown at once, then sent on the version it was made on. The server's answer puts it
     * right; a queue changed meanwhile (409) is read again and taken as it now is.
     */
    private fun change(local: (PlayQueue) -> PlayQueue, send: suspend (Long) -> PlayQueue) {
        val q = _queue.value ?: return
        _queue.value = local(q)
        val n = ++sent
        scope.launch {
            val fresh = try {
                send(q.version)
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiError) {
                if (e.status == 409) runCatching { api.playQueue() }.getOrNull() else null
            } catch (_: Exception) {
                null
            }
            if (n != sent || _queue.value == null) return@launch
            // Refused or unreachable: what is shown goes back to the queue as it was.
            if (fresh == null) _queue.value = q else adopt(fresh)
        }
    }

    /** « J'aime » on the song playing, or taking it back. */
    fun like() {
        val q = _queue.value ?: return
        val cur = q.current ?: return
        val liked = !cur.liked
        _queue.value = q.copy(current = cur.copy(liked = liked))
        scope.launch { runCatching { api.musicFeedback(if (liked) "like" else "unlike", cur) } }
    }

    /** « Pas ce titre »: never again in this account's radio; the next song, to play at once. */
    fun notThis(playedMs: Long): PlayQueueItem? {
        val cur = _queue.value?.current ?: return null
        scope.launch { runCatching { api.musicFeedback("not_this", cur) } }
        return step("skipped", playedMs)
    }

    /**
     * The queue changed elsewhere (another device, the server), [fresh] as read again: taken whole, and its song played
     * if it is another than the one playing. An older version is ignored.
     */
    fun adopt(fresh: PlayQueue) {
        val q = _queue.value ?: return
        if (fresh.version < q.version || fresh.device_id != q.device_id) return
        sent++
        _queue.value = fresh
        val cur = fresh.current
        if (!fresh.ended && cur != null && cur.unavailable == null && !isPlaying(cur)) {
            heard = cur
            onPlay(cur)
        }
    }

    /** What a `music.queue.changed` event asks of this device: nothing, read the queue again, or stop. */
    fun heard(event: ServerEvent): QueueChange {
        val q = _queue.value ?: return QueueChange.None
        if (event.type != "music.queue.changed" && event.type != "changed") return QueueChange.None
        val o = runCatching { Json.parseToJsonElement(event.data).jsonObject }.getOrNull() ?: return QueueChange.None
        // Every device of the account hears every queue: only this device's counts.
        if (o["device_id"]?.jsonPrimitive?.contentOrNull != q.device_id) return QueueChange.None
        val reason = o["reason"]?.jsonPrimitive?.contentOrNull
        if (reason == "moved_away") return QueueChange.MovedAway
        val version = o["version"]?.jsonPrimitive?.longOrNull ?: return QueueChange.None
        if (version <= q.version) return QueueChange.None
        return if (reason == "transferred") QueueChange.Transferred else QueueChange.Newer
    }

    /** The music stopped, or something else plays: the queue is no longer this player's to drive. */
    fun leave(positionMs: Long? = null) {
        positionMs?.let { position(it) }
        _queue.value = null
        heard = null
        sent++
    }

    private fun report(r: PlayReport) {
        pending += r
        val batch = pending.toList()
        val n = ++sent
        scope.launch {
            val q = try {
                api.advancePlayQueue(batch)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Kept, in order, for the next report: a report is never blocking.
                return@launch
            }
            pending.removeAll(batch.toSet())
            if (n != sent || _queue.value == null) return@launch
            _queue.value = q
            val cur = q.current
            if (!q.ended && cur != null && cur.unavailable == null && !isPlaying(cur)) {
                heard = cur
                onPlay(cur)
            }
        }
    }

    companion object {
        /**
         * Whether [event] sends music to this device while it plays none: a `transferred` change; the server tells it
         * to this device only, and the queue read then says whose it is.
         */
        fun transferHere(event: ServerEvent): Boolean {
            if (event.type != "music.queue.changed" && event.type != "changed") return false
            val o = runCatching { Json.parseToJsonElement(event.data).jsonObject }.getOrNull() ?: return false
            return o["reason"]?.jsonPrimitive?.contentOrNull == "transferred"
        }

        /** The same song at the same place of a queue: its id, and what it plays. */
        fun PlayQueueItem.sameSong(other: PlayQueueItem): Boolean =
            id == other.id && track_id == other.track_id && video_id == other.video_id

        private var keeps: Pair<String, Boolean>? = null

        /**
         * Whether the server keeps queues for this account, asked once for each [key] (server and account): a server
         * from before ADR 0057 has no such route, a child account no music player of its own. A network failure says
         * no for now and is asked again next time.
         */
        suspend fun keepsQueues(api: Api, key: String): Boolean {
            keeps?.takeIf { it.first == key }?.let { return it.second }
            val yes = try {
                api.playQueue(1)
                true
            } catch (e: ApiError) {
                if (e.status in 400..499) false else return false
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                return false
            }
            keeps = key to yes
            return yes
        }
    }
}
