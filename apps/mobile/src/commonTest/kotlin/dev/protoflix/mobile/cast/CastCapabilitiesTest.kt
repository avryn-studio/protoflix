package dev.protoflix.mobile.cast

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class CastCapabilitiesTest {
    @Test
    fun anUnknownReceiverIsDeclaredWhatEveryOnePlays() {
        // A TV with Cast built in says 4K and still fails HEVC in the receiver (the reference Hyundai).
        for (model in listOf("Chromecast", "HYUNDAI 4K Android TV", "")) {
            val c = castCapabilities(model)
            assertEquals("chromecast@1", c.profile)
            assertEquals(listOf("h264"), c.video.map { it.codec }, model)
            assertEquals(1080, c.video.single().max_height)
            assertTrue(c.audio.any { it.codec == "aac" })
            // 6-channel AAC was refused by the Hyundai's receiver: stereo only, the server mixes down.
            assertTrue(c.audio.all { (it.max_channels ?: 2) <= 2 })
        }
    }

    @Test
    fun whatFailedHereIsTakenOffButNeverTheConversionTarget() {
        val c = castCapabilities("Chromecast Ultra", setOf("hevc", "flac", "h264", "aac"))
        assertEquals(listOf("h264", "vp9"), c.video.map { it.codec })
        assertTrue(c.audio.none { it.codec == "flac" })
        assertTrue(c.audio.any { it.codec == "aac" })
    }

    @Test
    fun aFourKReceiverAlsoTakesHevcVp9AndHdr() {
        for (model in listOf("Chromecast Ultra", "Chromecast with Google TV", "Google TV Streamer")) {
            val c = castCapabilities(model)
            assertEquals(listOf("h264", "hevc", "vp9"), c.video.map { it.codec }, model)
            assertTrue("hdr10" in c.video.first { it.codec == "hevc" }.hdr.orEmpty(), model)
        }
    }
}
