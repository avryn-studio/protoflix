package dev.protoflix.mobile.ui

import kotlin.time.Clock
import kotlin.time.Instant

/*
 * Local times without a date library (few dependencies): the platform says the zone's offset at an instant, the
 * calendar is the proleptic Gregorian one, worked out here.
 */

/** The local zone's offset from UTC at [epochMs], in milliseconds. */
expect fun zoneOffsetMs(epochMs: Long): Long

fun nowMs(): Long = Clock.System.now().toEpochMilliseconds()

/** An ISO-8601 instant as epoch milliseconds; null when it cannot be read. */
fun epochOf(iso: String?): Long? = iso?.let { runCatching { Instant.parse(it).toEpochMilliseconds() }.getOrNull() }

/** A moment on the local wall clock. [weekday] is 1 (Monday) to 7. */
data class LocalMoment(val year: Int, val month: Int, val day: Int, val hour: Int, val minute: Int, val weekday: Int)

fun localMoment(epochMs: Long): LocalMoment {
    val local = epochMs + zoneOffsetMs(epochMs)
    val days = local.floorDiv(86_400_000L)
    val ms = (local).mod(86_400_000L)
    // Days to a civil date (H. Hinnant's algorithm).
    val z = days + 719_468
    val era = z.floorDiv(146_097L)
    val doe = z - era * 146_097
    val yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365
    val doy = doe - (365 * yoe + yoe / 4 - yoe / 100)
    val mp = (5 * doy + 2) / 153
    val d = (doy - (153 * mp + 2) / 5 + 1).toInt()
    val m = (if (mp < 10) mp + 3 else mp - 9).toInt()
    val y = (yoe + era * 400 + if (m <= 2) 1 else 0).toInt()
    val weekday = ((days + 3).mod(7L) + 1).toInt()
    return LocalMoment(y, m, d, (ms / 3_600_000).toInt(), (ms / 60_000 % 60).toInt(), weekday)
}

/** "20:45", on the local clock. */
fun hourMinute(epochMs: Long): String = localMoment(epochMs).let { "${it.hour.toString().padStart(2, '0')}:${it.minute.toString().padStart(2, '0')}" }

/** The local midnight starting the day of [epochMs]. */
fun dayStart(epochMs: Long): Long {
    val m = localMoment(epochMs)
    return epochMs - (m.hour * 3_600_000L + m.minute * 60_000L + (epochMs).mod(60_000L))
}
