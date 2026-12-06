package dev.protoflix.tv.ui.player

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AudioRetryStepTest {
    @Test
    fun theSetsDecoderFailingTriesStereoThenFfmpeg() {
        assertEquals("stereo", audioRetryStep(channels = 6, stereoOn = false, ffmpegTried = false, ffmpegDecodes = true, ffmpegDecoderFailed = false))
        assertEquals("ffmpeg", audioRetryStep(channels = 6, stereoOn = true, ffmpegTried = false, ffmpegDecodes = true, ffmpegDecoderFailed = false))
        assertNull(audioRetryStep(channels = 6, stereoOn = true, ffmpegTried = true, ffmpegDecodes = true, ffmpegDecoderFailed = false))
    }

    @Test
    fun stereoIsSkippedForTwoChannels() {
        assertEquals("ffmpeg", audioRetryStep(channels = 2, stereoOn = false, ffmpegTried = false, ffmpegDecodes = true, ffmpegDecoderFailed = false))
        assertNull(audioRetryStep(channels = 2, stereoOn = false, ffmpegTried = false, ffmpegDecodes = false, ffmpegDecoderFailed = false))
    }

    @Test
    fun ffmpegsOwnDecoderFailingGoesStraightToTheServer() {
        // DTS-HD 7.1 that only FFmpeg reads, its isolated process not starting: no stereo, no second FFmpeg try.
        assertNull(audioRetryStep(channels = 8, stereoOn = false, ffmpegTried = false, ffmpegDecodes = true, ffmpegDecoderFailed = true))
    }
}
