package dev.protoflix.tv

import dev.protoflix.tv.remote.Seen
import dev.protoflix.tv.remote.clockAhead
import dev.protoflix.tv.remote.older
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

class FreshnessTest {
    private val sent = "2026-12-13T12:00:00Z"
    private val sentMs = Instant.parse(sent).toEpochMilli()

    @Test
    fun aTvSetAMinuteAheadStillObeys() {
        val tvNow = sentMs + 60_000
        val ahead = clockAhead("Sun, 13 Dec 2026 12:00:00 GMT", tvNow)!!
        assertEquals(-60_000L, ahead)
        assertFalse(older(sent, tvNow + ahead, 30_000))
        assertTrue(older(sent, tvNow + 31_000 + ahead, 30_000))
    }

    @Test
    fun aDateThatCannotBeReadDecidesNothing() {
        assertNull(clockAhead(null, 0))
        assertNull(clockAhead("yesterday", 0))
        assertFalse(older("", Long.MAX_VALUE / 2, 0))
    }

    @Test
    fun aCommandGivenTwiceIsRunOnce() {
        val s = Seen(keep = 2)
        assertTrue(s.first("a"))
        assertFalse(s.first("a"))
        assertTrue(s.first("b"))
        assertTrue(s.first("c"))
        assertFalse(s.first("b"))
        assertTrue(s.first("")) // an older server's command without an id
        assertTrue(s.first(""))
    }
}
