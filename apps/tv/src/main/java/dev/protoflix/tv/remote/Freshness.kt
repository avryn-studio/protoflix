package dev.protoflix.tv.remote

import java.time.Instant
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter

/* Which commands the TV runs: each once, and none that is old news (ADR 0044). */

/** How far the server's clock ([date], an HTTP `Date`) is ahead of [now], in ms; null when it cannot be read. */
internal fun clockAhead(date: String?, now: Long): Long? =
    runCatching { ZonedDateTime.parse(date, DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli() - now }.getOrNull()

/** Whether [at] (RFC 3339) is more than [limitMs] before [serverNow]; false when it cannot be read. */
internal fun older(at: String, serverNow: Long, limitMs: Long): Boolean =
    runCatching { Instant.parse(at).toEpochMilli() }.getOrNull()?.let { serverNow - it > limitMs } ?: false

/** The last commands heard: one the stream gives twice is run once. */
internal class Seen(private val keep: Int = 64) {
    private val ids = LinkedHashSet<String>()

    /** True the first time [id] is met. */
    @Synchronized
    fun first(id: String): Boolean {
        if (id.isEmpty()) return true
        if (!ids.add(id)) return false
        if (ids.size > keep) ids.remove(ids.first())
        return true
    }
}
