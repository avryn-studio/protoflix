package dev.protoflix.mobile.screens

import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.TvProgramme
import dev.protoflix.mobile.ui.LocalMoment
import dev.protoflix.mobile.ui.localMoment
import dev.protoflix.mobile.ui.zoneOffsetMs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class LiveTest {
    /** The wall clock of an instant written in UTC, whatever the zone the tests run in. */
    private fun utc(epochMs: Long): LocalMoment = localMoment(epochMs - zoneOffsetMs(epochMs))

    @Test
    fun calendarWithoutALibrary() {
        assertEquals(LocalMoment(1970, 1, 1, 0, 0, 4), utc(0))
        // 2023-11-14T22:13:20Z, a Tuesday.
        assertEquals(LocalMoment(2023, 11, 14, 22, 13, 2), utc(1_700_000_000_000L))
        // A leap day, a Thursday.
        assertEquals(LocalMoment(2024, 2, 29, 12, 0, 4), utc(1_709_208_000_000L))
        // The last minute of a year.
        assertEquals(LocalMoment(2025, 12, 31, 23, 59, 3), utc(1_767_225_540_000L))
    }

    @Test
    fun channelsGoRoundAtTheirEnds() {
        val line = listOf(Channel("a"), Channel("b"), Channel("c"))
        assertEquals("b", channelAfter(line, "a", 1)?.id)
        assertEquals("a", channelAfter(line, "c", 1)?.id)
        assertEquals("c", channelAfter(line, "a", -1)?.id)
        assertEquals("a", channelAfter(line, "gone", 1)?.id)
        assertNull(channelAfter(emptyList(), "a", 1))
    }

    @Test
    fun themesInTheSitesOrderOnlyThoseThere() {
        val line = listOf(Channel("1", category = "sport"), Channel("2", category = "tnt"), Channel("3", category = "odd"), Channel("4"))
        assertEquals(listOf("tnt", "sport"), themesOf(line))
    }

    @Test
    fun programmeProgressAndMinutesLeft() {
        val p = TvProgramme(start = "2026-11-10T20:00:00Z", end = "2026-11-10T21:00:00Z")
        val at = 1_794_340_800_000L + 15 * 60_000 // 20:15Z
        assertEquals(0.25f, programmeProgress(p, at))
        assertEquals(45, minutesLeft(p, at))
        assertNull(programmeProgress(TvProgramme(start = "nonsense"), at))
    }
}
