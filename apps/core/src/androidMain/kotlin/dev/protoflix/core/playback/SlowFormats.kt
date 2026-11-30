package dev.protoflix.core.playback

import android.content.Context

/**
 * What the app's own video decoder (ADR 0042) could not keep up with on this phone, seen in real playback and kept
 * on the device: the declaration then promises less, and the server converts those films instead. The phone's
 * class gives the first guess ([DeviceCaps]); this corrects it downwards, for [KEEP_MS]: a phone that was hot, on
 * battery saver or busy that day is trusted again a month later.
 *
 * Per server codec: the tallest picture still declared. H.264 is the one exception: its declaration is the hardware's
 * (8 bits), the software only adds 10 bits, so a slow 10-bit H.264 takes 10 bits off whatever its size.
 */
class SlowFormats(context: Context, private val now: () -> Long = System::currentTimeMillis) {
    private val prefs = context.getSharedPreferences("carried_video_limits", Context.MODE_PRIVATE)

    /** The tallest picture still declared for [codec] in software, or null when nothing recent was seen. 0: none. */
    fun maxHeight(codec: String): Int? = prefs.getInt(codec, -1).takeIf { it >= 0 && fresh(codec) }

    /** Whether 10-bit H.264 was too slow, lately. */
    val h264TenBitSlow: Boolean get() = prefs.getBoolean(H264_TEN_BIT, false) && fresh(H264_TEN_BIT)

    /** Our decoder dropped too many pictures of [codec] at [height] ([bitDepth] when known). */
    fun record(codec: String, height: Int, bitDepth: Int?) {
        if (codec == "h264") {
            // Only what is known to be 10 bits: an 8-bit H.264 in software is the hardware's affair, not this one's.
            if (bitDepth != null && bitDepth > 8) prefs.edit().putBoolean(H264_TEN_BIT, true).putLong(at(H264_TEN_BIT), now()).apply()
            return
        }
        val below = STEPS.firstOrNull { it < height } ?: 0
        val known = maxHeight(codec)
        if (known == null || below < known) prefs.edit().putInt(codec, below).putLong(at(codec), now()).apply()
    }

    private fun fresh(key: String) = now() - prefs.getLong(at(key), 0) < KEEP_MS

    private fun at(key: String) = "$key@at"

    companion object {
        private const val H264_TEN_BIT = "h264-10bit"

        /** How long a slowness seen is believed. */
        const val KEEP_MS = 30L * 24 * 60 * 60 * 1000

        /** Heights a limit falls to, tallest first: 1080p, 720p, 576p (PAL, DVD). Below that, nothing. */
        val STEPS = listOf(1088, 720, 576)
    }
}
