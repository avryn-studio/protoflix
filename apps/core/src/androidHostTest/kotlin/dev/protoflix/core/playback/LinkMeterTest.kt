package dev.protoflix.core.playback

import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.Test

class LinkMeterTest {
    @Test
    fun `says nothing until enough has passed`() {
        val meter = LinkMeter()
        meter.add(500_000, 1_000_000)
        assertNull(meter.take())
    }

    @Test
    fun `the rate is the bytes over the time spent reading them`() {
        val meter = LinkMeter()
        meter.add(1_250_000, 1_000_000_000) // 10 megabits in one second
        assertEquals(10_000_000L, meter.take())
    }

    @Test
    fun `each answer starts a new measure`() {
        val meter = LinkMeter()
        meter.add(2_000_000, 1_000_000_000)
        meter.take()
        assertNull(meter.take())
    }
}
