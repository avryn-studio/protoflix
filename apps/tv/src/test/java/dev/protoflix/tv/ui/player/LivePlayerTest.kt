package dev.protoflix.tv.ui.player

import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.Marker
import dev.protoflix.core.api.TvProgramme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant
import java.time.ZoneOffset

class LivePlayerTest {
    private val line = listOf(Channel("a", "A", 2), Channel("b", "B", 5), Channel("c", "C", 14))

    @Test
    fun zappingGoesRoundTheLineUp() {
        assertEquals("b", channelAfter(line, "a", 1)?.id)
        assertEquals("a", channelAfter(line, "c", 1)?.id)
        assertEquals("c", channelAfter(line, "a", -1)?.id)
        assertEquals("a", channelAfter(line, "gone", 1)?.id)
        assertNull(channelAfter(emptyList(), "a", 1))
    }

    private fun programme(start: String, end: String) = TvProgramme("p", "a", start, end, "T")

    @Test
    fun programmeProgressStaysWithinItsSlot() {
        val p = programme("2026-11-07T20:00:00Z", "2026-11-07T21:00:00Z")
        val at = { s: String -> Instant.parse(s).toEpochMilli() }
        assertEquals(0.5f, programmeProgress(p, at("2026-11-07T20:30:00Z"))!!, 0.001f)
        assertEquals(0f, programmeProgress(p, at("2026-11-07T19:00:00Z"))!!, 0f)
        assertEquals(1f, programmeProgress(p, at("2026-11-07T22:00:00Z"))!!, 0f)
        assertNull(programmeProgress(null, 0))
        assertNull(programmeProgress(programme("bad", "2026-11-07T21:00:00Z"), 0))
    }

    @Test
    fun hoursReadInTheGivenZone() {
        assertEquals("21:05", hourOf("2026-11-07T20:05:00Z", ZoneOffset.ofHours(1)))
        assertNull(hourOf(null))
    }
}

class MarkerActionTest {
    private fun m(kind: String) = dev.protoflix.core.api.Marker(kind, 0, 1000)

    @org.junit.Test
    fun okPressesAButtonOnlyWhenOneIsShown() {
        org.junit.Assert.assertTrue(hasMarkerAction(m("recap"), skipIntro = true, hasNext = false))
        org.junit.Assert.assertTrue(hasMarkerAction(m("intro"), skipIntro = false, hasNext = false))
        org.junit.Assert.assertFalse(hasMarkerAction(m("intro"), skipIntro = true, hasNext = false))
        org.junit.Assert.assertTrue(hasMarkerAction(m("credits"), skipIntro = false, hasNext = true))
        // Credits of a film or a last episode show nothing: OK must still pause.
        org.junit.Assert.assertFalse(hasMarkerAction(m("credits"), skipIntro = false, hasNext = false))
        org.junit.Assert.assertFalse(hasMarkerAction(null, skipIntro = false, hasNext = true))
    }
}
