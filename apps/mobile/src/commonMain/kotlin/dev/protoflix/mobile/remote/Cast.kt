package dev.protoflix.mobile.remote

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteEvent
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.core.remote.listenRemote
import dev.protoflix.core.remote.remoteTargets
import dev.protoflix.core.remote.sendRemote
import dev.protoflix.mobile.cast.CastDevice
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.ui.LocalSession
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.time.TimeSource

/**
 * The phone's side of "cast and remote" (ADR 0044): the TVs it can reach, the one it drives, and what that TV shows,
 * kept live by the server's event stream while the app is in front.
 */
object Cast {
    /** The TVs announced, those this account may drive first. */
    var targets by mutableStateOf<List<RemoteTarget>>(emptyList())

    /** Cast receivers of the network (Chromecast, Google TV): they play a film's address themselves, the phone their remote. */
    var receivers by mutableStateOf<List<CastDevice>>(emptyList())

    /**
     * The Cast receivers worth a line of their own: a TV already listed with ProtoFlix is not shown twice, unless
     * ProtoFlix is closed there and may not open itself, when Google Cast is the way that works.
     */
    fun otherReceivers(): List<CastDevice> {
        val listed = targets.filter { !it.offline && !closed(it) }
        return receivers.filter { r ->
            val same = listed.count { t -> t.name.equals(r.name, true) || (r.model.isNotBlank() && t.name.contains(r.model, true)) }
            // Two TVs of one model: nothing says which of them this receiver is, it stays.
            same != 1 || receivers.count { it.model == r.model } > 1 && listed.none { it.name.equals(r.name, true) }
        }
    }

    /** ProtoFlix is not in front on this TV, and nothing can open it: neither itself nor the server, not paired with the TV. */
    fun closed(t: RemoteTarget): Boolean = t.state?.front == false && !t.can_launch && !t.wholeTv

    /** The picker was opened from a film playing on a Cast receiver: it offers this phone, and replaces that player. */
    var fromCast by mutableStateOf(false)

    /** The TV this phone drives: the bar at the bottom follows it. */
    var active by mutableStateOf<String?>(null)

    /** The TV driven last, kept on this phone from one launch to the next: the remote opens on it. */
    var last by mutableStateOf<String?>(null)

    /** The TVs were asked for at least once; [lookFailed]: the server did not answer. */
    var looked by mutableStateOf(false)
    var lookFailed by mutableStateOf(false)

    /** The picker is open, with what to send once a TV is chosen (null: only choosing a TV to drive). */
    var picking by mutableStateOf(false)
    var toSend by mutableStateOf<RemoteCommand?>(null)

    /** What to do when the picker is closed with nothing sent: the film paused for it goes on. */
    var whenDropped: (() -> Unit)? = null

    /** What was last sent, until the TV shows it took it. */
    data class Trip(
        val deviceId: String,
        val command: RemoteCommand,
        /** The server's name for it, once it answered. */
        val id: String? = null,
        val received: Boolean = false,
        /** What played before, to tell the new title's start. */
        val before: String? = null,
    )

    var trip by mutableStateOf<Trip?>(null)

    /** What the TV did not answer to: offered again. */
    var unanswered by mutableStateOf<Trip?>(null)

    /** Waiting for another account's TV to accept: its device id. */
    var waiting by mutableStateOf<String?>(null)

    /** What that TV holds until then. */
    private var asked: Trip? = null

    /** Something to tell (a string key of [Problem]), shown once. */
    var problem by mutableStateOf<Problem?>(null)

    /** What [problem] kept from happening, when sending it again makes sense. */
    var retry by mutableStateOf<Trip?>(null)

    private fun fail(p: Problem, what: Trip?) {
        problem = p
        retry = what?.takeIf { p.again }
    }

    /** The message is read: nothing is offered any more. */
    fun dismiss() {
        problem = null
        retry = null
    }

    /** When the active TV's state was heard, for its position between two states. */
    var heardAt by mutableLongStateOf(0L)

    /** [again]: the same press may work once the viewer has done what the message says. */
    enum class Problem(val again: Boolean = false) {
        Refused, RefusedLately, Closed(true), Failed(true), Unreachable(true), Asleep(true), Off(true), NobodyAnswered(true),
        TooYoung, TooOld, Unpaired, NoService(true), NoField,
    }

    /** Where what this phone types goes: ProtoFlix's own fields, the field (or search) of the app in front, nowhere. */
    enum class Typing { App, System, None }

    fun typingOf(t: RemoteTarget?): Typing = when {
        t == null -> Typing.None
        t.wholeTv && t.state?.front != true -> if (t.system_typing || t.system_search != null) Typing.System else Typing.None
        t.keyboard && t.state?.front != false -> Typing.App
        else -> Typing.None
    }

    private val clock = TimeSource.Monotonic.markNow()
    fun now(): Long = clock.elapsedNow().inWholeMilliseconds

    fun target(id: String?): RemoteTarget? = targets.firstOrNull { it.device_id == id }

    /**
     * The TV the bar follows: the one this phone drives while it plays, otherwise one it may drive that plays
     * something on its own (started from the TV itself), this account's first. Driven straight away: no cast needed.
     */
    fun watched(): RemoteTarget? {
        target(active)?.takeIf { it.state?.playingSomething == true }?.let { return it }
        return targets.filter { it.allowed && it.state?.playingSomething == true }.minByOrNull { if (it.same_account) 0 else 1 }
    }

    /**
     * The TV the bar stays on: what [watched] gives, else the one this phone drives though nothing plays there, so that
     * the remote is always one touch away.
     */
    fun near(): RemoteTarget? = sending() ?: watched() ?: target(active)?.takeIf { it.allowed && !it.offline }

    /** The TV a title is on its way to: the bar shows it from the press on. */
    private fun sending(): RemoteTarget? = trip?.takeIf { it.command.plays }?.let { target(it.deviceId) }

    /** This TV takes the remote's keys now: ProtoFlix is there, or the TV's own service answers for it. */
    fun reachable(t: RemoteTarget): Boolean = t.allowed && (!t.offline || t.wholeTv)

    /**
     * The TV the remote opens on, without a question: the one driven, the one driven last, one that plays, else the
     * first of the list. Another is chosen from the remote itself. Null: no TV at all.
     */
    fun choice(): RemoteTarget? =
        target(active)?.takeIf(::reachable) ?: target(last)?.takeIf(::reachable) ?: watched()
            ?: targets.firstOrNull(::reachable) ?: target(last) ?: targets.firstOrNull()

    /** Opens the picker; [command] is sent to the TV chosen. */
    fun pick(command: RemoteCommand?, fromCast: Boolean = false, whenDropped: (() -> Unit)? = null) {
        toSend = command
        this.whenDropped = whenDropped
        this.fromCast = fromCast
        picking = true
    }

    /** [c] as this TV takes it: an older server refuses a word it does not know. */
    fun to(t: RemoteTarget, c: RemoteCommand, own: Boolean): RemoteCommand =
        c.copy(playAs = if (own && t.as_me) "me" else null, up_next = if (c.up_next == true && t.up_next && !own) true else null)

    /**
     * The TVs that can take [c]: a playlist is the account's own, another account's TV would not find it.
     */
    fun offered(c: RemoteCommand?): List<RemoteTarget> =
        if (c?.item_ids?.any { it.startsWith("pll_") } == true) targets.filter { it.same_account } else targets

    private val scope by lazy { CoroutineScope(SupervisorJob() + Dispatchers.Main) }

    /** [send], whatever becomes of the page it was asked from: a player that closes takes no title with it. */
    fun push(api: Api, deviceId: String, command: RemoteCommand) {
        scope.launch { send(api, deviceId, command) }
    }

    /** Sends to a TV; a play command makes it the active one. False when it did not leave: [problem] says why. */
    suspend fun send(api: Api, deviceId: String, command: RemoteCommand): Boolean {
        unanswered = null
        dismiss()
        val mine = Trip(deviceId, command, before = target(deviceId)?.state?.item_id)
        trip = mine
        try {
            val r = api.sendRemote(deviceId, command)
            if (command.plays) active = deviceId
            // The server answers for the TV's own service: ProtoFlix there says nothing of it.
            if (command.system == true) {
                if (trip === mine) trip = null
                return true
            }
            waiting = if (r.status == "pending") deviceId else null
            // Pressed again meanwhile: the last press is the one followed.
            if (r.status == "pending") asked = mine
            if (trip === mine) {
                trip = if (r.status == "pending") null else mine.copy(id = r.id)
                target(deviceId)?.let { follow(it) }
            }
            return true
        } catch (e: ApiError) {
            // A TV that refused this account answers `refused` for an hour after (audit V1, zone 6).
            fail(when (e.code) {
                "device_unreachable" -> Problem.Unreachable
                "refused" -> Problem.RefusedLately
                "not_for_this_tv" -> Problem.TooYoung
                "tv_too_old" -> Problem.TooOld
                "tv_not_paired" -> Problem.Unpaired
                "tv_service_unreachable" -> Problem.NoService
                "tv_no_text_field" -> Problem.NoField
                else -> Problem.Failed
            }, mine)
            if (e.code == "device_unreachable") off(deviceId)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            fail(Problem.Failed, mine)
        }
        if (trip === mine) trip = null
        return false
    }

    /** The TV left: still in the list, as one to turn on, if this account has the use of it. */
    private fun off(deviceId: String) {
        targets = targets.mapNotNull { t ->
            if (t.device_id != deviceId) t else if (t.allowed) t.copy(offline = true, state = null, gone = false) else null
        }.sorted()
        // Paired, its own service still takes the keys: the remote stays on it.
        if (active == deviceId && target(deviceId)?.let(::reachable) != true) active = null
        if (trip?.deviceId == deviceId) trip = null
    }

    private fun List<RemoteTarget>.sorted() = sortedWith(compareBy({ it.offline }, { !it.allowed }, { it.name }))

    /** Where the last press stands, from what its TV now says. */
    private fun follow(t: RemoteTarget) {
        val s = t.state ?: return
        unanswered?.let { if (it.deviceId == t.device_id && it.id != null && it.id == s.last_command) unanswered = null }
        val p = trip?.takeIf { it.deviceId == t.device_id && it.id != null } ?: return
        // A TV of before does not say what it took: nothing to wait for, except a title's start.
        if (!s.passes) {
            if (!p.command.plays || (s.playingSomething && s.item_id != p.before)) trip = null
            return
        }
        val received = p.received || s.last_command == p.id
        trip = when {
            !received -> p
            !p.command.plays || s.error != null -> null
            s.playingSomething && (s.item_id == p.command.item_id || s.item_id != p.before) -> null
            else -> p.copy(received = true)
        }
    }

    /**
     * Waits for [p]'s answer: three seconds for the TV to say it took it, longer for a title to start. The TVs are read
     * once more before calling one silent: this phone's own stream may be the one that was cut.
     */
    internal suspend fun await(api: Api, p: Trip) {
        if (p.id == null) return
        if (p.received || target(p.deviceId)?.state?.passes != true) {
            delay(START_MS)
            if (trip == p) trip = null
            return
        }
        delay(ANSWER_MS)
        if (trip != p) return
        refresh(api)
        if (trip == p) {
            trip = null
            unanswered = p
        }
    }

    /** Nobody answered on the TV within the server's wait. */
    internal fun gaveUp(deviceId: String) {
        if (waiting != deviceId) return
        waiting = null
        fail(Problem.NobodyAnswered, asked?.takeIf { it.deviceId == deviceId })
    }

    private const val ANSWER_MS = 3_000L
    private const val START_MS = 20_000L
    internal const val ACCORD_MS = 62_000L

    suspend fun refresh(api: Api) {
        val list = try {
            api.remoteTargets()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // The TVs known stay listed: a server that restarts makes nothing disappear.
            looked = true
            lookFailed = true
            return
        }
        looked = true
        lookFailed = false
        targets = list.sorted()
        heardAt = now()
        if (active != null && list.none { it.device_id == active && reachable(it) }) active = null
        list.forEach { follow(it) }
    }

    internal fun heard(e: RemoteEvent) {
        when (e) {
            is RemoteEvent.State -> {
                val t = e.target
                val driven = t.device_id == active
                val sent = trip?.takeIf { it.deviceId == t.device_id && it.command.plays }
                if (t.gone) off(t.device_id) else {
                    targets = (targets.filterNot { it.device_id == t.device_id } + t).sorted()
                    follow(t)
                }
                if (driven) {
                    heardAt = now()
                    val p = when (t.state?.error) {
                        null -> null
                        "cannot_launch" -> Problem.Closed
                        "screen_saver" -> Problem.Asleep
                        else -> Problem.Failed
                    }
                    // Said again by the TV's next state: the way out offered the first time stays.
                    if (p != null && (sent != null || p != problem)) fail(p, sent)
                }
            }
            is RemoteEvent.Answer -> if (e.answer.device_id == waiting) {
                waiting = null
                if (e.answer.accepted) active = e.answer.device_id else problem = Problem.Refused
            }
            else -> Unit
        }
    }
}

/** Keeps [Cast] live while the app is in front: what the TVs show, their answers. */
@Composable
fun CastSync() {
    val session = LocalSession.current
    val settings = LocalPlatform.current.settings
    LaunchedEffect(Unit) { if (Cast.last == null) Cast.last = settings[LAST_TV] }
    LaunchedEffect(Cast.active) { Cast.active?.let { Cast.last = it; settings[LAST_TV] = it } }
    // In front only: a phone in a pocket keeps no stream open.
    LaunchedEffect(session.token, session.foreground) {
        val api = session.api ?: return@LaunchedEffect
        if (session.token == null || !session.foreground) return@LaunchedEffect
        api.listenRemote { e ->
            if (e is RemoteEvent.Connected) Cast.refresh(api) else Cast.heard(e)
        }
    }
    val trip = Cast.trip
    LaunchedEffect(trip) { session.api?.let { if (trip != null) Cast.await(it, trip) } }
    val waiting = Cast.waiting
    LaunchedEffect(waiting) { if (waiting != null) { delay(Cast.ACCORD_MS); Cast.gaveUp(waiting) } }
    // Out of the app, a notification keeps the TV at hand.
    val platform = LocalPlatform.current
    val driven = Cast.target(Cast.active)?.takeIf { it.allowed && it.state?.playingSomething == true }
    val notice = driven?.state?.let { CastNotice(driven.device_id, driven.name, it.title.orEmpty(), it.playing, (it.duration_ms - it.position_ms).coerceAtLeast(0)) }
    LaunchedEffect(notice?.copy(leftMs = 0), session.token) { platform.castNotice(notice.takeIf { session.token != null }) }
    // The Cast receivers, looked for while the app is in front and signed in: mDNS on the local network only.
    val casting = LocalPlatform.current.casting
    if (casting != null) {
        LaunchedEffect(session.token, session.foreground) {
            if (session.token == null || !session.foreground) return@LaunchedEffect
            val stop = casting.look()
            try {
                casting.devices.collect { Cast.receivers = it }
            } finally {
                stop()
            }
        }
    }
}

private const val LAST_TV = "remote.last_tv"

/** What this phone drives on a TV, for the system's notification; [leftMs]: until the title ends, 0 when not known. */
data class CastNotice(val deviceId: String, val tv: String, val title: String, val playing: Boolean, val leftMs: Long)
