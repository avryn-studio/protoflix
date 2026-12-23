package dev.protoflix.core.remote

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ServerEvent
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.events
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlin.time.TimeSource
import kotlinx.serialization.SerialName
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
    /** The last command this TV took, by its id: « envoyé » became « reçu ». Null on a TV of before. */
    val last_command: String? = null,
    /** This TV knows how to play a title with the sender's own account. */
    val passes: Boolean = false,
    /** ProtoFlix is in front on the TV; null on a TV of before, which does not say. */
    val front: Boolean? = null,
    /** The TV is asleep, its screen off; null on a TV of before, which does not say. */
    val asleep: Boolean? = null,
    /** This TV takes what a phone types. */
    val keyboard: Boolean = false,
    /** The field that waits for text on the TV, if any. */
    val typing: RemoteTyping? = null,
    /** This TV's address at home, when it carries Google's remote service: the server may drive the whole TV. */
    val address: String? = null,
    /** Its stream from the server is open: what is sent now is heard. */
    val hears: Boolean = false,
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

/** A text field open on the TV; [id] changes with the field. Never one that holds a secret. */
@Serializable
data class RemoteTyping(val id: Int = 0, val label: String = "", val text: String = "")

/** A TV a phone may drive. [allowed]: same account, or accepted by the TV; its [state] is given only then. */
@Serializable
data class RemoteTarget(
    val device_id: String,
    val name: String = "",
    val account_name: String = "",
    val same_account: Boolean = false,
    val allowed: Boolean = false,
    val can_launch: Boolean = false,
    /** It can play with this account, while staying on its own. */
    val as_me: Boolean = false,
    /** Signed in to another account, whose own next episode the server can send (`up_next` of a command). */
    val up_next: Boolean = false,
    /** It takes what a phone types ([RemoteCommand.text]), and its server too. */
    val keyboard: Boolean = false,
    /** `paired`: the whole TV can be driven, every app; `available`: after a pairing; null: ProtoFlix only. */
    val system: String? = null,
    /** In the app in front on the TV, a field waits for text. */
    val system_typing: Boolean = false,
    /** No field there, but what is typed, once confirmed, opens the search of this app (its name). */
    val system_search: String? = null,
    /** Known, but off or away from the server. */
    val offline: Boolean = false,
    val state: RemoteState? = null,
    val gone: Boolean = false,
) {
    val wholeTv: Boolean get() = system == "paired"
}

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
    /** With play: `me` for this account's own resume point and history; null for the TV's. */
    @SerialName("as") val playAs: String? = null,
    /** With play: a series, no episode chosen; the TV's account goes on where it is. Only to a target with `up_next`. */
    val up_next: Boolean? = null,
    val text: String? = null,
    val submit: Boolean? = null,
    /** With key, text and listen: to the TV itself, whatever app is in front. Only to a target whose `system` is `paired`. */
    val system: Boolean? = null,
) {
    val plays: Boolean get() = type.startsWith("play")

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
        /** The whole text of the field open on the TV; with [submit] and no field, a search. Only to a target with `keyboard`. */
        fun text(text: String, submit: Boolean = false) = RemoteCommand("text", text = text, submit = if (submit) true else null)
        fun key(key: String) = RemoteCommand("key", key = key)
        /** Keeps the link with the TV open, and says whether a field waits for text. */
        val listen = RemoteCommand("listen", system = true)
        /** Asks another account's TV for its accord and nothing else: a track no title has, which every TV leaves alone. */
        val ask = audio("-")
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
    val text: String? = null,
    val submit: Boolean? = null,
    /** With play: the title is played as the person who sent it, this shown with each request. */
    val pass: String? = null,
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
private data class CodeBody(val code: String)

@Serializable
private data class AnswerBody(val accept: Boolean)

/* Routes */

/** The TVs announced, those this account may drive first, then its own that are off (none from a server of before). */
suspend fun Api.remoteTargets(): List<RemoteTarget> = get("/api/v1/remote/devices?known=true", ListSerializer(RemoteTarget.serializer()))

suspend fun Api.sendRemote(deviceId: String, command: RemoteCommand): SendResult =
    call("POST", "/api/v1/remote/devices/${esc(deviceId)}/commands", Wire.encodeToString(RemoteCommand.serializer(), command), SendResult.serializer())!!

/** Makes the TV show a code, to drive all its apps. */
suspend fun Api.pairTv(deviceId: String) {
    call("POST", "/api/v1/remote/devices/${esc(deviceId)}/system", null, String.serializer())
}

/** The code read on the TV. */
suspend fun Api.pairTvCode(deviceId: String, code: String) {
    call("PUT", "/api/v1/remote/devices/${esc(deviceId)}/system", Wire.encodeToString(CodeBody.serializer(), CodeBody(code)), String.serializer())
}

/** Only ProtoFlix is driven again. For the account signed in on the TV. */
suspend fun Api.unpairTv(deviceId: String) {
    call("DELETE", "/api/v1/remote/devices/${esc(deviceId)}/system", null, String.serializer())
}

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

/** The TV is adding someone: those it refused may ask again at once. */
suspend fun Api.welcomeRemote() {
    call("DELETE", "/api/v1/remote/devices/current/refusals", null, String.serializer())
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
    /** The stream (re)opened: what was missed is to be read again. [date]: the server's clock (HTTP `Date`). */
    data class Connected(val date: String? = null) : RemoteEvent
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
 * server closes the stream. [onEvent] hears [RemoteEvent.Connected] at each opening: read the state again. What was sent
 * while the stream was down is heard once it is back, each event once.
 */
suspend fun Api.listenRemote(onEvent: suspend (RemoteEvent) -> Unit) {
    var last: String? = null
    var wait = 1_000L
    while (true) {
        val started = currentTimeMs()
        try {
            last = events(listOf("remote"), last, onOpen = { onEvent(RemoteEvent.Connected(it)) }) { e -> readRemoteEvent(e)?.let { onEvent(it) } }
            wait = if (currentTimeMs() - started > 10_000L) 200L else 1_000L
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
