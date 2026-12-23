package dev.protoflix.tv.ui.screens

import org.junit.Assert.assertEquals
import org.junit.Test

class SongLineTest {
    @Test
    fun `a press moves by ten seconds, a held key by thirty`() {
        assertEquals(70_000L, seekTarget(60_000, 200_000, forward = true, repeats = 0))
        assertEquals(50_000L, seekTarget(60_000, 200_000, forward = false, repeats = 0))
        assertEquals(90_000L, seekTarget(60_000, 200_000, forward = true, repeats = 12))
    }

    @Test
    fun `the line never leaves the song`() {
        assertEquals(0L, seekTarget(4_000, 200_000, forward = false, repeats = 0))
        assertEquals(199_000L, seekTarget(195_000, 200_000, forward = true, repeats = 0))
        assertEquals(0L, seekTarget(0, 500, forward = true, repeats = 0))
    }
}
