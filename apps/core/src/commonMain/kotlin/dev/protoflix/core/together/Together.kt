package dev.protoflix.core.together

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.events
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.serializer
import kotlin.math.abs
import kotlin.math.max
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

/*
 * Synced playback (ADR 0064), as the TV and the phone follow a room: the server keeps the room's state, each player
 * sets itself on the expected position. Here the calls, the server's clock, the sums, the room this app is in, and
 * the follower that drives a player; the apps only say what their player does and show what it tells.
 */

@Serializable
data class TogetherMedia(
    val item_id: String,
    val title_id: String,
    val season: Int? = null,
    val episode: Int? = null,
    val name: String = "",
)

@Serializable
data class TogetherMember(
    val id: String,
    val name: String = "",
    val creator: Boolean = false,
    val buffering: Boolean = false,
    val position_ms: Long = 0,
    val you: Boolean = false,
)

@Serializable
data class TogetherRoom(
    val id: String,
    val code: String,
    val media: TogetherMedia,
    val playing: Boolean = false,
    val position_ms: Long = 0,
    val at_ms: Long = 0,
    val version: Long = 0,
    val waiting_for: List<String> = emptyList(),
    val members: List<TogetherMember> = emptyList(),
    val last_by: String? = null,
)

@Serializable
data class TogetherReply(val room: TogetherRoom, val server_time_ms: Long)

@Serializable
private data class OpenBody(val item_id: String, val title_id: String, val season: Int?, val episode: Int?, val position_ms: Long, val playing: Boolean = false)

@Serializable
private data class JoinBody(val code: String)

@Serializable
private data class ActBody(
    val type: String,
    val position_ms: Long? = null,
    val item_id: String? = null,
    val title_id: String? = null,
    val season: Int? = null,
    val episode: Int? = null,
)

@Serializable
private data class BeatBody(val position_ms: Long, val buffering: Boolean)

private const val BASE = "/api/v1/together"

/* ---------- The server's clock ---------- */

/** The server's clock from the calls' round trips: the offset of the shortest of the last few. */
class TogetherClock {
    private val samples = ArrayDeque<Pair<Long, Long>>() // round trip, offset
    var offsetMs = 0L
        private set

    fun sample(sentAt: Long, receivedAt: Long, serverMs: Long) {
        val rtt = max(0L, receivedAt - sentAt)
        samples.addLast(rtt to serverMs - (sentAt + receivedAt) / 2)
        while (samples.size > 8) samples.removeFirst()
        offsetMs = samples.minBy { it.first }.second
    }

    fun now(local: Long) = local + offsetMs
}

/* ---------- The sums ---------- */

object TogetherSums {
    /** Beyond this, the player jumps to the expected position. */
    const val SEEK_MS = 1500L
    /** Under SEEK_MS and beyond this, the player plays a little faster or slower until it catches up. */
    const val NUDGE_MS = 300L
    /** A catch-up under way goes on until the gap is this small, so the rate does not flip at NUDGE_MS. */
    const val SETTLED_MS = 100L

    /** Where the room is at [serverNow]. A resume announced ahead holds the position until it comes. */
    fun expectedMs(r: TogetherRoom, serverNow: Long): Long =
        if (r.playing && serverNow > r.at_ms) r.position_ms + (serverNow - r.at_ms) else r.position_ms

    /** Whether the room plays now, and not only from an instant still to come. */
    fun runsNow(r: TogetherRoom, serverNow: Long) = r.playing && serverNow >= r.at_ms

    /** A jump, or the rate that closes a gap (local minus expected); [catching]: a catch-up is under way. */
    fun correction(driftMs: Long, catching: Boolean = false): Pair<Boolean, Float> {
        val a = abs(driftMs)
        return when {
            a > SEEK_MS -> true to 1f
            a > (if (catching) SETTLED_MS else NUDGE_MS) -> false to (if (driftMs > 0) 0.95f else 1.05f)
            else -> false to 1f
        }
    }

    /** Of two replies of the same room, the newer. */
    fun newer(a: TogetherReply?, b: TogetherReply?): TogetherReply? = when {
        a == null -> b
        b == null || b.room.id != a.room.id -> a
        b.room.version > a.room.version -> b
        else -> a
    }
}

/* ---------- The calls ---------- */

/** The calls, each one a sample of the server's clock. 403 module_disabled when the module is off. */
@OptIn(ExperimentalTime::class)
class TogetherCalls(
    val api: Api,
    val clock: TogetherClock = TogetherClock(),
    private val local: () -> Long = { Clock.System.now().toEpochMilliseconds() },
) {
    private suspend fun call(method: String, path: String, body: String?): TogetherReply {
        val sent = local()
        val r = api.call(method, path, body, TogetherReply.serializer())!!
        clock.sample(sent, local(), r.server_time_ms)
        return r
    }

    suspend fun open(m: TogetherMedia, positionMs: Long, playing: Boolean = false) = call(
        "POST", "$BASE/rooms",
        Wire.encodeToString(OpenBody.serializer(), OpenBody(m.item_id, m.title_id, m.season, m.episode, max(0, positionMs), playing)),
    )

    suspend fun join(code: String) = call("POST", "$BASE/join", Wire.encodeToString(JoinBody.serializer(), JoinBody(code.trim())))
    suspend fun get(room: String) = call("GET", "$BASE/rooms/${api.esc(room)}", null)

    suspend fun act(room: String, type: String, positionMs: Long? = null, media: TogetherMedia? = null) = call(
        "POST", "$BASE/rooms/${api.esc(room)}/actions",
        Wire.encodeToString(
            ActBody.serializer(),
            ActBody(type, positionMs?.let { max(0, it) }, media?.item_id, media?.title_id, media?.season, media?.episode),
        ),
    )

    suspend fun beat(room: String, positionMs: Long, buffering: Boolean) = call(
        "POST", "$BASE/rooms/${api.esc(room)}/heartbeat",
        Wire.encodeToString(BeatBody.serializer(), BeatBody(max(0, positionMs), buffering)),
    )

    suspend fun leave(room: String) {
        api.call("DELETE", "$BASE/rooms/${api.esc(room)}/members/me", null, String.serializer())
    }

    fun serverNow() = clock.now(local())
}

/* ---------- The room this app is in ---------- */

/**
 * The room this app is in, and the item it last saw there: it outlives one player screen (the next episode opens
 * another). Left with « Quitter », or by the server when the app stops beating (20 s).
 */
object TogetherHold {
    data class Held(val room: String, val item: String)

    private val _held = MutableStateFlow<Held?>(null)
    val held: StateFlow<Held?> = _held.asStateFlow()

    fun hold(h: Held?) {
        _held.value = h
    }
}

/* ---------- The follower ---------- */

/** What a player says of itself and does, for the follower. Positions are the film's, in ms. */
interface TogetherPlayer {
    /** What plays here; null while unknown. */
    val media: TogetherMedia?
    /** Whether [setSpeed] does something: not on a tunnelled TV player, which then closes gaps by exact jumps. */
    val changesSpeed: Boolean get() = true
    fun positionMs(): Long
    /** The wish to play (not whether a frame moves: a player waiting for data still wishes to). */
    fun wantsPlay(): Boolean
    /** Waiting for data. */
    fun waiting(): Boolean
    fun play()
    fun pause()
    fun seekTo(ms: Long)
    fun setSpeed(speed: Float)
}

/** What others did, said once: the apps put it in their words. */
sealed interface TogetherNotice {
    data class Paused(val who: String) : TogetherNotice
    data class Played(val who: String) : TogetherNotice
    data class Seeked(val who: String, val toMs: Long) : TogetherNotice
    data class Joined(val who: String) : TogetherNotice
    data class Left(val who: String) : TogetherNotice
    data class Waiting(val names: List<String>) : TogetherNotice
    data object Ready : TogetherNotice
}

/**
 * Drives [player] after the room held in [TogetherHold], while [run] lasts: the room's state moves the player
 * (play or pause, a jump when far, a rate a little off when near) and the person's own play, pause and jumps,
 * seen on the player, go to the room. [goTo] opens another title or episode when the room moves on.
 */
@OptIn(ExperimentalTime::class)
class TogetherFollower(
    private val calls: TogetherCalls,
    private val api: Api,
    private val player: TogetherPlayer,
    private val notify: (TogetherNotice) -> Unit,
    private val goTo: (TogetherMedia, startMs: Long) -> Unit,
    private val local: () -> Long = { Clock.System.now().toEpochMilliseconds() },
) {
    private val _reply = MutableStateFlow<TogetherReply?>(null)
    /** The room as last heard, while this player is in it. */
    val reply: StateFlow<TogetherReply?> = _reply.asStateFlow()

    private var jobs = emptyList<Job>()
    internal var scope: CoroutineScope? = null

    // What the follower asked of the player, to tell the person's own moves from its own.
    private var desired: Boolean? = null
    private var appliedAt = 0L
    private var ourSeekTarget: Long? = null
    private var ourSeekAt = 0L
    private var lastPos: Long? = null
    private var lastTick = 0L
    private var speed = 1f
    private var waitingSince: Long? = null
    /** Since when the player has had its data for this room and item: before SETTLE_MS, what it does is its own start-up
     *  (a start in pause, then a play; a start on the keyframe before the position), never the person. */
    private var steadySince: Long? = null
    /** Once settled, it stays so for this room and item: a wait after a jump of the person's is not a start-up. */
    private var settled = false
    private var waitingSent = false
    private var seenVersion = -1L
    private var seenRoom: TogetherRoom? = null
    private var movingOn = false

    /** Opens a room on what plays, at the position. */
    suspend fun open() {
        val m = player.media ?: return
        val r = calls.open(m, player.positionMs(), player.wantsPlay())
        TogetherHold.hold(TogetherHold.Held(r.room.id, r.room.media.item_id))
        desired = null
        take(r)
    }

    /** « Quitter »: out of the room for good. */
    suspend fun leave() {
        val h = TogetherHold.held.value ?: return
        TogetherHold.hold(null)
        _reply.value = null
        player.setSpeed(1f)
        runCatching { calls.leave(h.room) }
    }

    /** Follows the held room in [scope] (the player screen's); [stop] or the scope's end stops. */
    fun run(scope: CoroutineScope) {
        stop()
        this.scope = scope
        jobs = listOf(
            scope.launch { follow() },
            scope.launch { beats() },
            scope.launch { stream() },
        )
    }

    fun stop() {
        jobs.forEach { it.cancel() }
        jobs = emptyList()
        if (speed != 1f) player.setSpeed(1f).also { speed = 1f }
    }

    internal fun take(r: TogetherReply) {
        val held = TogetherHold.held.value ?: return
        if (r.room.id != held.room) return
        _reply.value = TogetherSums.newer(_reply.value, r)
    }

    private fun fail(e: Throwable) {
        if (e is CancellationException) throw e
        // The room closed, this device was dropped, or the module turned off: out of it.
        if (e is ApiError && (e.status == 404 || e.code == "module_disabled")) {
            TogetherHold.hold(null)
            _reply.value = null
            if (speed != 1f) player.setSpeed(1f).also { speed = 1f }
        }
    }

    private suspend fun guarded(block: suspend () -> TogetherReply) {
        try {
            take(block())
        } catch (e: Throwable) {
            fail(e)
        }
    }

    private suspend fun stream() {
        var last: String? = null
        while (true) {
            val room = TogetherHold.held.value?.room
            if (room == null) {
                delay(1000)
                continue
            }
            try {
                if (_reply.value?.room?.id != room) guarded { calls.get(room) }
                last = api.events(listOf("together"), last) { ev ->
                    if (ev.type == "together.state") {
                        runCatching { Wire.decodeFromString(TogetherReply.serializer(), ev.data) }.getOrNull()?.let(::take)
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                delay(3000) // the stream comes back; the heartbeats keep the state meanwhile
            }
        }
    }

    private suspend fun beats() {
        var lastBeat = 0L
        while (true) {
            val room = TogetherHold.held.value?.room
            val now = local()
            val w = waitingSince?.let { now - it >= WAIT_COUNTS_MS } ?: false
            if (room != null && player.media != null && (now - lastBeat >= BEAT_MS || w != waitingSent)) {
                waitingSent = w
                lastBeat = now
                guarded { calls.beat(room, player.positionMs(), w) }
            }
            delay(250)
        }
    }

    private suspend fun follow() {
        while (true) {
            runCatching { tick() }.onFailure { if (it is CancellationException) throw it }
            delay(TICK_MS)
        }
    }

    /** One look at the room and the player. */
    internal fun tick() {
        val now = local()
        val here = player.media
        val pos = player.positionMs()
        waitingSince = if (player.waiting()) (waitingSince ?: now) else null
        val held = TogetherHold.held.value
        val r = _reply.value?.room?.takeIf { held != null && it.id == held.room }
        if (r == null || here == null) {
            lastPos = null
            steadySince = null
            settled = false
            if (speed != 1f) player.setSpeed(1f).also { speed = 1f }
            return
        }
        val serverNow = calls.serverNow()

        // Another title or episode.
        if (r.media.item_id != here.item_id) {
            steadySince = null
            settled = false
            if (movingOn) return
            movingOn = true
            if (held!!.item == r.media.item_id) {
                // The room is where this app last saw it: the person moved on here. The room follows.
                later {
                    guarded {
                        calls.act(r.id, "item", pos, here).also { TogetherHold.hold(TogetherHold.Held(r.id, it.room.media.item_id)) }
                    }
                    movingOn = false
                }
            } else {
                TogetherHold.hold(TogetherHold.Held(r.id, r.media.item_id))
                goTo(r.media, TogetherSums.expectedMs(r, serverNow))
            }
            return
        }
        if (held!!.item != r.media.item_id) TogetherHold.hold(TogetherHold.Held(r.id, r.media.item_id))

        // A new state: what others did, said once.
        if (r.version != seenVersion) {
            seenRoom?.takeIf { it.id == r.id }?.let { before -> notices(before, r) }
            seenRoom = r
            seenVersion = r.version
        }

        val expected = TogetherSums.expectedMs(r, serverNow)
        val runs = TogetherSums.runsNow(r, serverNow)
        if (!settled) {
            steadySince = if (player.waiting()) null else (steadySince ?: now)
            settled = steadySince?.let { now - it >= SETTLE_MS } == true
        }

        // The person's own jump, seen on the player: to the room.
        val prev = lastPos
        if (prev != null && desired != null && settled) {
            val dt = now - lastTick
            val predicted = prev + if (player.wantsPlay() && !player.waiting()) (dt * speed).toLong() else 0L
            val ours = ourSeekTarget?.let { abs(pos - it) < 3000 } == true
            if (abs(pos - predicted) > USER_SEEK_MS && !ours && now - ourSeekAt > 1000) {
                ourSeekTarget = pos
                ourSeekAt = now
                lastPos = pos
                lastTick = now
                later { guarded { calls.act(r.id, "seek", pos) } }
                return
            }
        }
        lastPos = pos
        lastTick = now

        // The person's own play or pause: to the room.
        val wish = player.wantsPlay()
        if (settled && desired == runs && wish != runs && now - appliedAt > 800) {
            desired = wish
            appliedAt = now
            later { guarded { calls.act(r.id, if (wish) "play" else "pause", pos) } }
            return
        }

        // The room's play or pause, again while the player is still starting and plays or pauses on its own.
        if (desired != runs || (!settled && wish != runs)) {
            desired = runs
            appliedAt = now
            if (runs) player.play() else player.pause()
        }

        // Far: jump (not again while a jump of ours is under way). Near and playing: a rate a little off.
        val drift = pos - expected
        val recent = now - ourSeekAt < 3000
        if (!runs || player.waiting()) {
            if (speed != 1f) player.setSpeed(1f).also { speed = 1f }
            if (!runs && abs(drift) > TogetherSums.SEEK_MS && !recent) seek(expected, now)
            return
        }
        if (!player.changesSpeed) {
            if (abs(drift) > NO_RATE_SEEK_MS && !recent) seek(expected, now)
            return
        }
        val (jump, rate) = TogetherSums.correction(drift, speed != 1f)
        if (jump) {
            if (!recent) seek(expected, now)
            return
        }
        if (rate != speed) {
            speed = rate
            player.setSpeed(rate)
        }
    }

    private fun seek(to: Long, now: Long) {
        ourSeekTarget = to
        ourSeekAt = now
        if (speed != 1f) player.setSpeed(1f).also { speed = 1f }
        player.seekTo(to)
    }

    private fun notices(before: TogetherRoom, r: TogetherRoom) {
        val by = r.last_by
        val me = r.members.firstOrNull { it.you }?.name
        when {
            r.waiting_for.isNotEmpty() && r.waiting_for != before.waiting_for -> notify(TogetherNotice.Waiting(r.waiting_for))
            r.waiting_for.isEmpty() && before.waiting_for.isNotEmpty() && r.playing -> notify(TogetherNotice.Ready)
            by != null && by != me && r.playing != before.playing ->
                notify(if (r.playing) TogetherNotice.Played(by) else TogetherNotice.Paused(by))
            by != null && by != me && abs(r.position_ms - TogetherSums.expectedMs(before, r.at_ms)) > 2000 ->
                notify(TogetherNotice.Seeked(by, r.position_ms))
        }
        val ids = before.members.map { it.id }.toSet()
        val joined = r.members.firstOrNull { it.id !in ids && !it.you }
        val left = before.members.firstOrNull { m -> r.members.none { it.id == m.id } }
        if (joined != null) notify(TogetherNotice.Joined(joined.name)) else if (left != null) notify(TogetherNotice.Left(left.name))
    }

    /** The calls [tick] starts run in the screen's scope, set by [run]. */
    private fun later(block: suspend () -> Unit) {
        scope?.launch { block() }
    }

    companion object {
        const val TICK_MS = 250L
        const val BEAT_MS = 3000L
        /** Waiting for data this long counts as waiting: shorter waits are nobody's business. */
        const val WAIT_COUNTS_MS = 1000L
        /** A move of the position this far from where it should be is a jump of the person's. */
        const val USER_SEEK_MS = 2000L
        /** How long the player has its data before its plays, pauses and jumps count as the person's. */
        const val SETTLE_MS = 1500L
        /** On a player without rates, the gap that calls for a jump. */
        const val NO_RATE_SEEK_MS = 500L
    }
}

/** Joins a room by its code; the player of its title then follows it. */
suspend fun TogetherCalls.joinAndHold(code: String): TogetherReply {
    val r = join(code)
    TogetherHold.hold(TogetherHold.Held(r.room.id, r.room.media.item_id))
    return r
}

/** The shared [dev.protoflix.core.playback.Playback] as the follower sees it; [media] says what it plays. */
fun dev.protoflix.core.playback.Playback.togetherPlayer(media: () -> TogetherMedia?): TogetherPlayer {
    val p = this
    return object : TogetherPlayer {
        override val media get() = media()
        override fun positionMs() = p.aimedPosition()
        override fun wantsPlay() = p.wantsPlay
        override fun waiting() = p.buffering.value
        override fun play() = p.play()
        override fun pause() = p.pause()
        override fun seekTo(ms: Long) = p.seekTo(ms)
        override fun setSpeed(speed: Float) = p.setSpeed(speed)
    }
}
