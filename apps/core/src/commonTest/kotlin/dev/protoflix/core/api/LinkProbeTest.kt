package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class LinkProbeTest {
    @Test
    fun nothingCameIsNoMeasure() {
        assertNull(estimateBps(emptyList()))
        assertNull(estimateBps(listOf(0L to 0L)))
    }

    @Test
    fun theBurstIsSetAside() {
        // 512 Ko at once (the burst), then 1 Mo in 2 s: 4 Mb/s, not the burst's speed.
        val points = listOf(5L to 524_288L, 2_005L to 524_288L + 1_000_000L)
        assertEquals(4_000_000L, estimateBps(points))
    }

    @Test
    fun aLinkTooSlowToPassTheBurstCountsAllItCarried() {
        // 300 Ko in 2,5 s: under the burst, so all that came over all the time.
        assertEquals(960_000L, estimateBps(listOf(1_000L to 100_000L, 2_500L to 300_000L)))
    }

    @Test
    fun aReadFasterThanTheClockIsTakenOverTwentyMs() {
        assertEquals(40_000_000L, estimateBps(listOf(0L to 100_000L)))
    }
}
