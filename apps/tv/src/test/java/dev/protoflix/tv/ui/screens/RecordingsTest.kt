package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.Recording
import dev.protoflix.tv.ui.player.clock
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RecordingsTest {
    @Test
    fun `a recording lasts from its start to its end`() {
        assertEquals(6_300_000L, recordingLength(Recording("r", start = "2026-11-07T20:05:00Z", end = "2026-11-07T21:50:00Z")))
        assertNull(recordingLength(Recording("r", start = "2026-11-07T20:05:00Z")))
        assertNull(recordingLength(Recording("r", start = "bad", end = "2026-11-07T21:50:00Z")))
    }

    @Test
    fun `only what exists plays`() {
        assertTrue(Recording("r", state = "finished").playable)
        assertTrue(Recording("r", state = "running").playable)
        assertFalse(Recording("r", state = "waiting_start_time").playable)
        assertFalse(Recording("r", state = "failed").playable)
    }

    @Test
    fun `the clock drops the hours under an hour`() {
        assertEquals("0:00", clock(0))
        assertEquals("5:09", clock(309_000))
        assertEquals("1:05:09", clock(3_909_000))
    }
}
