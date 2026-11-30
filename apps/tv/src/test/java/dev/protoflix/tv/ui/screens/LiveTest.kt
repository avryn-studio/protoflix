package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.Channel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant

class LiveTest {
    private val line = listOf(
        Channel("a", "A", 2, category = "tnt"),
        Channel("b", "B", 5, category = "news"),
        Channel("c", "C", 400, category = null),
        Channel("d", "D", 14, category = "tnt"),
    )

    @Test
    fun themesKeepTheSitesOrderAndOnlyWhatExists() {
        assertEquals(listOf("tnt", "news"), themesOf(line))
    }

    @Test
    fun aThemeFiltersAndAllKeepsEverything() {
        assertEquals(listOf("a", "d"), channelsOf(line, "tnt").map { it.id })
        assertEquals(4, channelsOf(line, ALL_THEMES).size)
    }

    @Test
    fun minutesLeftRoundUpAndNeverGoNegative() {
        val now = Instant.parse("2026-11-07T20:00:00Z").toEpochMilli()
        assertEquals(36, minutesLeft("2026-11-07T20:35:30Z", now))
        assertEquals(0, minutesLeft("2026-11-07T19:00:00Z", now))
        assertNull(minutesLeft(null, now))
        assertNull(minutesLeft("bad", now))
    }
}
