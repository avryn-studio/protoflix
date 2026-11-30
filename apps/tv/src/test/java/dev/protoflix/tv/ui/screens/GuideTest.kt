package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.TvProgramme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class GuideTest {
    private val hour = 3_600_000L
    private fun p(channel: String, start: String, end: String) = TvProgramme("x", channel, start, end, "T")

    @Test
    fun slotsAreGroupedSortedAndUnreadableOnesDropped() {
        val s = slotsByChannel(
            listOf(
                p("b", "2026-11-07T21:00:00Z", "2026-11-07T22:00:00Z"),
                p("a", "2026-11-07T21:00:00Z", "2026-11-07T22:00:00Z"),
                p("a", "2026-11-07T20:00:00Z", "2026-11-07T21:00:00Z"),
                p("a", "not a date", "2026-11-07T21:00:00Z"),
                p("a", "2026-11-07T23:00:00Z", "2026-11-07T23:00:00Z"),
            ),
        )
        assertEquals(setOf("a", "b"), s.keys)
        assertEquals(2, s.getValue("a").size)
        assertEquals(true, s.getValue("a")[0].startMs < s.getValue("a")[1].startMs)
    }

    private fun slot(startH: Int, endH: Int) = Slot(startH * hour, endH * hour, TvProgramme())

    @Test
    fun theCursorWalksProgrammeByProgrammeAndAnHourThroughGaps() {
        val slots = listOf(slot(1, 2), slot(2, 3), slot(5, 6))
        assertEquals(2 * hour, cursorAfter(slots, 1 * hour + 5))
        assertEquals(5 * hour, cursorAfter(slots, 2 * hour))
        assertEquals(7 * hour, cursorAfter(slots, 6 * hour))
        assertEquals(1 * hour, cursorBefore(slots, 2 * hour + 9))
        assertEquals(2 * hour, cursorBefore(slots, 5 * hour))
        assertEquals(2 * hour, cursorBefore(slots, 4 * hour))
        // Before everything the guide knows.
        assertEquals(0L, cursorBefore(slots, 1 * hour))
        assertNull(slotAt(slots, 4 * hour))
        assertEquals(slots[1], slotAt(slots, 2 * hour))
    }

    @Test
    fun theVisibleHoursMoveOnlyWhenTheCursorLeavesThem() {
        val half = hour / 2
        val origin = 10 * hour
        assertEquals(origin, originFor(origin, origin + hour))
        // Past the last half hour of the three on screen: moved, on a half hour, with the cursor in sight.
        val moved = originFor(origin, origin + 3 * hour)
        assertEquals(0L, moved % half)
        assertEquals(true, origin + 3 * hour >= moved && origin + 3 * hour < moved + 3 * hour - half)
        // Back before them.
        assertEquals(9 * hour, originFor(origin, 9 * hour + 5))
    }
}
