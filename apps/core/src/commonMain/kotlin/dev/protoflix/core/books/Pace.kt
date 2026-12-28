package dev.protoflix.core.books

import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlin.time.ExperimentalTime
import kotlin.time.Instant

/** What is on the screen, as the page of a chapter says it. */
data class Shown(
    /** Chapter of an EPUB, page of a PDF, from 0. */
    val place: Int,
    val offset: Int = 0,
    /** The first offset that is not on the screen any more. */
    val until: Int = 0,
    val percent: Double = 0.0,
    /** Pages of the chapter at this size. */
    val page: Int = 0,
    val pages: Int = 1,
    /** The end of the book is on the screen. */
    val end: Boolean = false,
    /** The first words shown: the name of a bookmark. */
    val text: String = "",
)

/** Read through from one screen to the next, not jumped to: only that ends a book. */
fun follows(before: Shown, s: Shown): Boolean =
    if (s.place == before.place) s.offset <= before.until && s.offset >= before.offset else s.place == before.place + 1 && s.page == 0 && before.page >= before.pages - 1

/* How fast one reads, in letters a minute: learnt from the pages turned, kept on this device, never sent. */

const val USUAL_PACE = 1150
private val PACES = 300.0..4000.0

fun paceOf(raw: String?): Int = raw?.toIntOrNull()?.takeIf { it.toDouble() in PACES } ?: USUAL_PACE

/** The pace once this page is turned. Leafing through or a long pause teaches nothing. */
fun learnPace(pace: Int, before: Shown, s: Shown, ms: Long): Int {
    val letters = before.until - before.offset
    val next = (s.place == before.place && s.offset in before.until - 2..before.until + 2) || (s.place == before.place + 1 && s.offset == 0 && before.page >= before.pages - 1)
    if (!next || letters < 250 || ms < 4000) return pace
    val seen = letters / (ms / 60_000.0)
    return if (seen in PACES) (pace * 0.85 + seen * 0.15).roundToInt() else pace
}

/** Minutes left in the chapter, and in the book. */
fun minutesLeft(lengths: List<Int>, s: Shown, pace: Int): Pair<Int, Int> {
    if (s.end) return 0 to 0
    val chapter = max(0, lengths.getOrElse(s.place) { 0 } - s.offset)
    return (chapter.toDouble() / pace).roundToInt() to ((chapter + lengths.drop(s.place + 1).sum()).toDouble() / pace).roundToInt()
}

/**
 * The time spent on the pages while they are on the screen, said to [flush] a minute at a time and on leaving: the
 * day it was (by the clock here) and the seconds.
 */
class ReadingTime(private val now: () -> Long, private val offsetMs: (Long) -> Long, private val flush: (day: String, seconds: Int) -> Unit) {
    private var mark = 0L
    private var spent = 0L

    /** A page shown: someone is there. A page left open is not read for ever. */
    fun sign() {
        val at = now()
        if (mark != 0L) spent += min(LONGEST, max(0, at - mark))
        mark = at
        if (spent >= 60_000) say(at)
    }

    /** The reader goes away, or the screen does. */
    fun leave() {
        val at = now()
        if (mark != 0L) spent += min(LONGEST, max(0, at - mark))
        mark = 0
        say(at)
    }

    private fun say(at: Long) {
        val seconds = min(3600, (spent / 1000).toInt())
        if (seconds < 5) return
        spent -= seconds * 1000L
        flush(dayOf(at + offsetMs(at)), seconds)
    }

    private companion object { const val LONGEST = 5 * 60_000L }
}

/** YYYY-MM-DD of a local time in milliseconds. */
@OptIn(ExperimentalTime::class)
internal fun dayOf(localMs: Long): String = Instant.fromEpochMilliseconds(localMs).toString().take(10)
