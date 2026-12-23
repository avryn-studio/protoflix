package dev.protoflix.core.api

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeSource

/** A stream that stayed open this long worked: after a break it is opened again almost at once. */
private val STREAM_LIVED = 10.seconds

/** One message of the server's event stream: `jobs.updated`, `sessions.ended`… and its JSON. */
data class ServerEvent(val id: String?, val type: String, val data: String)

/**
 * Reads the server's event stream (GET /api/v1/events) until it closes (the server closes it after 15 minutes) or
 * breaks; [onEvent] hears each message. [lastId] resumes after the last one heard. Returns the last id, to resume with:
 * also when the connection breaks, after a short wait, so that the next opening neither loses what was sent meanwhile
 * nor hears again what was already heard. Throws only when the stream could not be opened, or when [onEvent] does.
 * [onOpen] hears each opening, with the server's `Date`.
 */
suspend fun Api.events(
    topics: List<String>, lastId: String?, onOpen: suspend (date: String?) -> Unit = {}, onEvent: suspend (ServerEvent) -> Unit,
): String? {
    val q = "/api/v1/events?topics=" + esc(topics.joinToString(","))
    var last = lastId
    stream(q, last?.let { mapOf("Last-Event-ID" to it) } ?: emptyMap()).use { r ->
        val opened = TimeSource.Monotonic.markNow()
        onOpen(r.header("Date"))
        val parser = SseParser()
        val buffer = ByteArray(8192)
        while (true) {
            val n = try {
                r.read(buffer)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // The network gave way. Soon again; less soon for a stream that does not live.
                delay(if (opened.elapsedNow() > STREAM_LIVED) 300 else 2_000)
                break
            }
            if (n < 0) break
            for (e in parser.feed(buffer, n)) {
                e.id?.let { last = it }
                onEvent(e)
            }
            // An id alone: where the stream stands, before anything happened.
            parser.lastId?.let { last = it }
        }
    }
    return last
}

/** The text/event-stream format, line by line: `id:`, `event:`, `data:`, a blank line ends a message. */
class SseParser {
    private val line = StringBuilder()
    private var pending = ByteArray(0)
    private var id: String? = null
    private var type = "message"
    private val data = StringBuilder()

    /** The last id read whole, with or without a message. */
    var lastId: String? = null
        private set

    fun feed(bytes: ByteArray, count: Int): List<ServerEvent> {
        // Bytes kept until a line ends: a UTF-8 character cut between two reads is never decoded in halves.
        val all = if (pending.isEmpty()) bytes.copyOf(count) else pending + bytes.copyOf(count)
        val out = mutableListOf<ServerEvent>()
        var start = 0
        for (i in all.indices) {
            if (all[i] == '\n'.code.toByte()) {
                val text = all.copyOfRange(start, i).decodeToString().removeSuffix("\r")
                line(text)?.let { out += it }
                start = i + 1
            }
        }
        pending = all.copyOfRange(start, all.size)
        // A line that never ends (a broken or hostile server) is dropped rather than held without limit.
        if (pending.size > MAX_LINE) pending = ByteArray(0)
        return out
    }

    private fun line(text: String): ServerEvent? {
        if (text.isEmpty()) {
            lastId = id
            if (data.isEmpty() && type == "message") return null
            val e = ServerEvent(id, type, data.toString())
            type = "message"
            data.clear()
            return e
        }
        if (text.startsWith(":")) return null // a comment: the server keeps the line alive
        val colon = text.indexOf(':')
        val field = if (colon < 0) text else text.substring(0, colon)
        val value = if (colon < 0) "" else text.substring(colon + 1).removePrefix(" ")
        when (field) {
            "id" -> id = value
            "event" -> type = value
            "data" -> {
                if (data.isNotEmpty()) data.append('\n')
                data.append(value)
                // A message too large for an event of this app is dropped whole.
                if (data.length > MAX_LINE) {
                    data.clear()
                    type = "message"
                }
            }
        }
        return null
    }
}

/** The largest line, and message, the event stream accepts: the server's events are a few hundred bytes. */
private const val MAX_LINE = 1 shl 20
