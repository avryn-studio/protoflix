package dev.protoflix.core.api

import kotlin.time.TimeSource

/*
 * The link's speed before a first session in « auto », as the web measures it (capabilities.ts, measureBandwidth):
 * one read of the server's test file, followed as it comes and stopped after PROBE_MS, the burst at its start set
 * aside. Without it a player opens the file as it is on a link that cannot carry it, and stops seconds later.
 */

/** What one read asks for: enough for a fast link to show its speed. */
private const val PROBE_BYTES = 4 * 1024 * 1024

/** The read stops there: a slow link is known by then, and the playback must not wait more. */
const val PROBE_MS = 2_500L

/** A read's start is not the link's pace: a burst lets it through at once (the modem's bucket, TCP's buffers). */
private const val BURST_BYTES = 512 * 1024L

/**
 * A link's speed from one read, as (ms since its first byte, bytes so far): the pace after the burst; on a link too
 * slow to get past it in time, all that came over all the time taken. Null when nothing came.
 */
fun estimateBps(points: List<Pair<Long, Long>>): Long? {
    val last = points.lastOrNull() ?: return null
    if (last.second <= 0) return null
    val after = points.firstOrNull { it.second >= BURST_BYTES }
    if (after != null && last.second - after.second >= 128 * 1024 && last.first - after.first >= 50) {
        return (last.second - after.second) * 8 * 1000 / (last.first - after.first)
    }
    return last.second * 8 * 1000 / maxOf(last.first, 20)
}

/** The link's speed in bits per second, or null when nothing came (the server then picks as before). */
suspend fun Api.probeLink(): Long? {
    val clock = TimeSource.Monotonic
    val t0 = clock.markNow()
    var first: TimeSource.Monotonic.ValueTimeMark? = null
    var got = 0L
    val points = ArrayList<Pair<Long, Long>>()
    try {
        stream("/api/v1/playback/bandwidth-test?bytes=$PROBE_BYTES") { n ->
            val f = first ?: clock.markNow().also { first = it }
            got += n
            points += f.elapsedNow().inWholeMilliseconds to got
            t0.elapsedNow().inWholeMilliseconds <= PROBE_MS
        }
    } catch (e: kotlin.coroutines.cancellation.CancellationException) {
        throw e
    } catch (_: Exception) {
        // cut, or the link failed: what came is the measure
    }
    return estimateBps(points)
}
