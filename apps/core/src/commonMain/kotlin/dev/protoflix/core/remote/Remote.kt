package dev.protoflix.core.remote

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ServerEvent
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.events
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlin.time.TimeSource
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer

/*
 * A phone sending a title to a TV and driving it (ADR 0044). Nothing goes from one to the other directly: the TV
 * announces itself and its state to the server, the phone's commands come to the TV through the event stream.
 */

/** An audio or subtitle track as the TV names it; [id] is what a command sends back. */
@Serializable
data class RemoteTrack(val id: String, val label: String, val selected: Boolean = false)

/** What a TV says of itself. [screen]: home, title, player, live, music, other. */
@Serializable
data class RemoteState(
    val screen: String = "home",
    val item_id: String? = null,
    val title: String? = null,
    val subtitle: String? = null,
    val image: String? = null,
    val playing: Boolean = false,
    val position_ms: Long = 0,
    val duration_ms: Long = 0,
    val audio: List<RemoteTrack> = emptyList(),
    val subtitles: List<RemoteTrack> = emptyList(),
    val volume: Int? = null,
    val muted: Boolean = false,
    val can_next: Boolean = false,
    val can_previous: Boolean = false,
    val controller: String? = null,
    val error: String? = null,
) {
    /** Something is open in a player: the remote shows its controls. */
    val playingSomething: Boolean get() = screen == "player" || screen == "live" || screen == "music"

    /** The position [elapsedMs] after this state was heard, while it plays. */
    fun positionAfter(elapsedMs: Long): Long {
        if (!playing) return position_ms
        val p = position_ms + elapsedMs.coerceAtLeast(0)
        return if (duration_ms > 0) p.coerceAtMost(duration_ms) else p
    }
}

/** A TV a phone may drive. [allowed]: same account, or accepted by the TV; its [state] is given only then. */
@Serializable
data class RemoteTarget(
    val device_id: String,
    val name: String = "",
    val account_name: String = "",
    val same_account: Boolean = false,
    val allowed: Boolean = false,
    val can_launch: Boolean = false,
    val state: RemoteState? = null,
    val gone: Boolean = false,
)

/** One command. Only the fields of its [type] are set; see the RemoteCommand schema of the API. */
@Serializable
data class RemoteCommand(
    val type: String,
    val item_id: String? = null,
    val parent_id: String? = null,
    val channel_id: String? = null,
    val item_ids: List<String>? = null,
    val index: Int? = null,
    val position_ms: Long? = null,
    val delta_ms: Long? = null,
    val track: String? = null,
    val level: Int? = null,
    val step: String? = null,
    val key: String? = null,
) {
    companion object {
        fun play(itemId: String, parentId: String? = null, positionMs: Long? = null) =
            RemoteCommand("play", item_id = itemId, parent_id = parentId, position_ms = positionMs)
        fun channel(channelId: String) = RemoteCommand("play_channel", channel_id = channelId)
        fun music(itemIds: List<String>, index: Int = 0) = RemoteCommand("play_music", item_ids = itemIds, index = index)
        fun seekTo(ms: Long) = RemoteCommand("seek", position_ms = ms.coerceAtLeast(0))
        fun seekBy(ms: Long) = RemoteCommand("seek", delta_ms = ms)
        fun audio(track: String) = RemoteCommand("audio", track = track)
        fun subtitles(track: String) = RemoteCommand("subtitles", track = track)
        fun volume(level: Int) = RemoteCommand("volume", level = level.coerceIn(0, 100))
        fun volumeStep(step: String) = RemoteCommand("volume", step = step)
        fun key(key: String) = RemoteCommand("key", key = key)
        val pause = RemoteCommand("pause")
        val resume = RemoteCommand("resume")
        val toggle = RemoteCommand("toggle")
        val stop = RemoteCommand("stop")
        val next = RemoteCommand("next")
        val previous = RemoteCommand("previous")
    }
}

/** [status]: sent, or pending until the TV accepts this account ([request_id]). */
@Serializable
data class SendResult(val status: String, val id: String = "", val request_id: String? = null)

/** Who sends a command, as the TV shows it. */
@Serializable
data class RemoteFrom(val account_id: String = "", val account_name: String = "", val device_id: String = "", val device_name: String = "") {
    val label: String get() = listOf(account_name, device_name).filter { it.isNotBlank() }.joinToString(" · ")
}

/** A command a TV receives. [at]: RFC 3339, when the server relayed it. */
@Serializable
data class DeliveredCommand(
    val id: String,
    val at: String = "",
    val from: RemoteFrom = RemoteFrom(),
    val type: String,
    val item_id: String? = null,
    val parent_id: String? = null,
    val channel_id: String? = null,
    val item_ids: List<String>? = null,
    val index: Int? = null,
    val position_ms: Long? = null,
    val delta_ms: Long? = null,
    val track: String? = null,
    val level: Int? = null,
    val step: String? = null,
    val key: String? = null,
)

/** Another account asks to drive the TV. */
@Serializable
data class RemoteRequest(val id: String, val from: RemoteFrom = RemoteFrom(), val expires_at: String = "")

/** The TV's answer, heard by the asking account. */
@Serializable
data class RemoteAnswer(val request_id: String, val device_id: String, val accepted: Boolean)

/** Another account a TV has accepted. */
@Serializable
data class RemoteGrant(val account_id: String, val account_name: String = "", val created_at: String = "")

@Serializable
private data class Announcement(val can_launch: Boolean, val state: RemoteState)

@Serializable
private data class AnswerBody(val accept: Boolean)

/* Routes */

/** The TVs announced, those this account may drive first. */
suspend fun Api.remoteTargets(): List<RemoteTarget> = get("/api/v1/remote/devices", ListSerializer(RemoteTarget.serializer()))

suspend fun Api.sendRemote(deviceId: String, command: RemoteCommand): SendResult =
    call("POST", "/api/v1/remote/devices/${esc(deviceId)}/commands", Wire.encodeToString(RemoteCommand.serializer(), command), SendResult.serializer())!!

/** The TV announces itself, every 30 s and at each change. */
suspend fun Api.announceRemote(canLaunch: Boolean, state: RemoteState) {
    call("PUT", "/api/v1/remote/devices/current", Wire.encodeToString(Announcement.serializer(), Announcement(canLaunch, state)), String.serializer())
}

suspend fun Api.leaveRemote() {
    call("DELETE", "/api/v1/remote/devices/current", null, String.serializer())
}

suspend fun Api.answerRemote(requestId: String, accept: Boolean) {
    call("POST", "/api/v1/remote/requests/${esc(requestId)}", Wire.encodeToString(AnswerBody.serializer(), AnswerBody(accept)), String.serializer())
}

suspend fun Api.remoteGrants(): List<RemoteGrant> = get("/api/v1/remote/devices/current/grants", ListSerializer(RemoteGrant.serializer()))

suspend fun Api.revokeRemote(accountId: String) {
    call("DELETE", "/api/v1/remote/devices/current/grants/${esc(accountId)}", null, String.serializer())
}

/* The event stream */

/** What the `remote` topic of the event stream says, read. */
sealed interface RemoteEvent {
    data class Command(val command: DeliveredCommand) : RemoteEvent
    data class Request(val request: RemoteRequest) : RemoteEvent
    data class State(val target: RemoteTarget) : RemoteEvent
    data class Answer(val answer: RemoteAnswer) : RemoteEvent
    /** The stream (re)opened: what was missed is to be read again. */
    data object Connected : RemoteEvent
}

/** Reads one message of the stream; null for one of another kind, or unreadable. */
fun readRemoteEvent(e: ServerEvent): RemoteEvent? = runCatching {
    when (e.type) {
        "remote.command" -> RemoteEvent.Command(Wire.decodeFromString(DeliveredCommand.serializer(), e.data))
        "remote.request" -> RemoteEvent.Request(Wire.decodeFromString(RemoteRequest.serializer(), e.data))
        "remote.state" -> RemoteEvent.State(Wire.decodeFromString(RemoteTarget.serializer(), e.data))
        "remote.answer" -> RemoteEvent.Answer(Wire.decodeFromString(RemoteAnswer.serializer(), e.data))
        else -> null
    }
}.getOrNull()

/**
 * Listens to the `remote` topic until cancelled, reconnecting after a failure (1 s, then up to 30 s) and when the
 * server closes the stream. [onEvent] hears [RemoteEvent.Connected] before each opening: read the state again.
 */
suspend fun Api.listenRemote(onEvent: suspend (RemoteEvent) -> Unit) {
    var last: String? = null
    var wait = 1_000L
    while (true) {
        val started = currentTimeMs()
        try {
            onEvent(RemoteEvent.Connected)
            last = events(listOf("remote"), last) { e -> readRemoteEvent(e)?.let { onEvent(it) } }
        } catch (c: CancellationException) {
            throw c
        } catch (_: Throwable) {
            // A stream that lived a while was fine: try again soon. One that keeps failing waits longer.
            wait = if (currentTimeMs() - started > 60_000L) 1_000L else (wait * 2).coerceAtMost(30_000L)
        }
        delay(wait)
    }
}

private val origin = TimeSource.Monotonic.markNow()

private fun currentTimeMs(): Long = origin.elapsedNow().inWholeMilliseconds
