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

    /** Something to send a film to: a TV with ProtoFlix or a Cast receiver. */
    val any: Boolean get() = targets.isNotEmpty() || receivers.isNotEmpty()

    /** The picker was opened from a film playing on a Cast receiver: it offers this phone, and replaces that player. */
    var fromCast by mutableStateOf(false)

    /** The TV this phone drove last: the bar at the bottom follows it. */
    var active by mutableStateOf<String?>(null)

    /** The picker is open, with what to send once a TV is chosen (null: only choosing a TV to drive). */
    var picking by mutableStateOf(false)
    var toSend by mutableStateOf<RemoteCommand?>(null)

    /** This account's resume point for what is sent, for a TV signed in to another account. */
    var resumeHint: Long? = null

    /** Waiting for another account's TV to accept: its device id. */
    var waiting by mutableStateOf<String?>(null)

    /** Something to tell (a string key of [Problem]), shown once. */
    var problem by mutableStateOf<Problem?>(null)

    /** When the active TV's state was heard, for its position between two states. */
    var heardAt by mutableLongStateOf(0L)

    enum class Problem { Refused, RefusedLately, Closed, Failed, Unreachable, Asleep }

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

    /** Opens the picker; [command] is sent to the TV chosen. */
    fun pick(command: RemoteCommand?, resumeMs: Long? = null, fromCast: Boolean = false) {
        toSend = command
        resumeHint = resumeMs
        this.fromCast = fromCast
        picking = true
    }

    /** Sends to a TV; a play command makes it the active one. */
    suspend fun send(api: Api, deviceId: String, command: RemoteCommand) {
        try {
            val r = api.sendRemote(deviceId, command)
            if (command.type.startsWith("play")) active = deviceId
            waiting = if (r.status == "pending") deviceId else null
            if (r.status == "sent" && command.type.startsWith("play")) {
                val t = target(deviceId)
                if (t != null && !t.can_launch && t.state?.screen == null) problem = Problem.Closed
            }
        } catch (e: ApiError) {
            // A TV that refused this account answers `refused` for an hour after (audit V1, zone 6).
            problem = when (e.code) {
                "device_unreachable" -> Problem.Unreachable
                "refused" -> Problem.RefusedLately
                else -> Problem.Failed
            }
            if (e.code == "device_unreachable") targets = targets.filterNot { it.device_id == deviceId }
        } catch (_: Exception) {
            problem = Problem.Failed
        }
    }

    suspend fun refresh(api: Api) {
        runCatching { api.remoteTargets() }.onSuccess { list ->
            targets = list
            heardAt = now()
            if (active != null && list.none { it.device_id == active }) active = null
        }
    }

    internal fun heard(e: RemoteEvent) {
        when (e) {
            is RemoteEvent.State -> {
                val t = e.target
                targets = if (t.gone) targets.filterNot { it.device_id == t.device_id }
                else (targets.filterNot { it.device_id == t.device_id } + t).sortedWith(compareBy({ !it.allowed }, { it.name }))
                if (t.device_id == active) {
                    heardAt = now()
                    if (t.gone) active = null
                    when (t.state?.error) {
                        null -> Unit
                        "cannot_launch" -> problem = Problem.Closed
                        "screen_saver" -> problem = Problem.Asleep
                        else -> problem = Problem.Failed
                    }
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
    // In front only: a phone in a pocket keeps no stream open.
    LaunchedEffect(session.token, session.foreground) {
        val api = session.api ?: return@LaunchedEffect
        if (session.token == null || !session.foreground) return@LaunchedEffect
        api.listenRemote { e ->
            if (e is RemoteEvent.Connected) Cast.refresh(api) else Cast.heard(e)
        }
    }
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
