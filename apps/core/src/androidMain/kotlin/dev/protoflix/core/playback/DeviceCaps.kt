package dev.protoflix.core.playback

import android.app.ActivityManager
import android.content.Context
import android.hardware.display.DisplayManager
import android.media.AudioFormat
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.os.Build
import android.view.Display
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioCapabilities
import dev.protoflix.core.api.AudioCap
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.VideoCap

/**
 * What this very device says it plays, TV or phone: decoders asked one by one, never assumed from a brand or a model.
 * "Detected" is all this proves (PRODUCT.md): a decoder that fails in practice is taken off for the visit.
 */
class DeviceCaps(
    val video: List<VideoCap>,
    val audio: List<AudioCap>,
    val hdrDisplay: List<String>,
    /** Entries the app's own FFmpeg alone decodes (ADR 0042), and whether it adds 10 bits to the hardware's H.264. */
    private val softwareOnly: Set<String> = emptySet(),
    private val h264TenBitInSoftware: Boolean = false,
    /** What real playback showed this phone too slow for: it lowers those entries at each declaration. */
    private val slow: SlowFormats? = null,
) {
    val videoSummary get() = video.joinToString(", ") { v ->
        val depth = if (v.bit_depths?.contains(10) == true) " 10 bits" else ""
        "${v.codec} ${v.max_width}×${v.max_height}$depth"
    }
    val audioSummary get() = audio.joinToString(", ") { "${it.codec} ${it.max_channels}" }
    val hdrSummary get() = hdrDisplay.joinToString(", ").ifEmpty { "SDR" }

    /** The declaration sent with a playback request, under the app's [profile]. Excludes what failed during this visit. */
    fun declare(profile: String, withoutCodecs: Set<String> = emptySet()) = Capabilities(
        profile = profile,
        video = video.filter { it.codec !in withoutCodecs }.mapNotNull(::learned),
        audio = audio.filter { it.codec !in withoutCodecs },
    )

    /** [v] as real playback left it: software entries lowered, or gone, where our decoder could not keep up. */
    private fun learned(v: VideoCap): VideoCap? {
        val slow = slow ?: return v
        if (v.codec == "h264" && h264TenBitInSoftware && slow.h264TenBitSlow) return v.copy(bit_depths = v.bit_depths?.minus(10))
        if (v.codec !in softwareOnly) return v
        val cap = slow.maxHeight(v.codec) ?: return v
        if (cap == 0) return null
        return if ((v.max_height ?: 0) > cap) v.copy(max_width = widthFor(cap), max_height = cap) else v
    }

    companion object {
        // MPEG-2, MPEG-4 Part 2 and VC-1 too: TV chipsets decode them in hardware (DVDs, DVB recordings, DivX), and the
        // reference TV has MPEG-2 and MPEG-4 (Realtek, 2026-11-27). Hardware only, like every codec but H.264 below.
        private val VIDEO = mapOf(
            "video/avc" to "h264", "video/hevc" to "hevc", "video/x-vnd.on2.vp9" to "vp9", "video/av01" to "av1",
            "video/mpeg2" to "mpeg2video", "video/mp4v-es" to "mpeg4", "video/wvc1" to "vc1",
        )
        // MPEG-1 Layer II (the sound of DVB recordings and DVDs) and DTS-HD, which some sets decode themselves.
        private val AUDIO = mapOf(
            "audio/mp4a-latm" to "aac", "audio/mpeg" to "mp3", "audio/ac3" to "ac3", "audio/eac3" to "eac3", "audio/eac3-joc" to "eac3",
            "audio/flac" to "flac", "audio/opus" to "opus", "audio/vorbis" to "vorbis", "audio/vnd.dts" to "dts", "audio/true-hd" to "truehd",
            "audio/mpeg-l2" to "mp2", "audio/vnd.dts.hd" to "dts",
        )

        private fun isSoftware(info: MediaCodecInfo): Boolean =
            if (Build.VERSION.SDK_INT >= 29) info.isSoftwareOnly
            else info.name.startsWith("OMX.google.") || info.name.startsWith("c2.android.")

        /**
         * The tallest picture the app's own FFmpeg (ADR 0042) is trusted with on this phone before any playback: 1088,
         * 720, 576, or 0 for none. A first guess from what the phone says of itself, never a benchmark: its media
         * performance class (Android 12+), its fastest core, its core count. Measured on a Pixel 9 Pro (class 35,
         * 3.1 GHz): HEVC 10 bits 1080p takes 0.63 of a core, MPEG-2 576p 0.14. Real playback corrects it ([SlowFormats]).
         */
        internal fun softwareTier(context: Context): Int {
            if (Build.SUPPORTED_64_BIT_ABIS.isEmpty()) return 0
            if ((context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager).isLowRamDevice) return 0
            val cores = Runtime.getRuntime().availableProcessors()
            if (cores < 4) return 0
            val performanceClass = if (Build.VERSION.SDK_INT >= 31) Build.VERSION.MEDIA_PERFORMANCE_CLASS else 0
            val fastest = fastestCoreKHz(cores)
            return when {
                performanceClass >= 31 || (fastest >= 2_400_000 && cores >= 6) -> 1088
                fastest >= 2_000_000 && cores >= 6 -> 720
                else -> 576
            }
        }

        /** The fastest core's top frequency, in kHz; 0 when the system does not say. */
        private fun fastestCoreKHz(cores: Int): Int = (0 until cores).maxOfOrNull { i ->
            runCatching { java.io.File("/sys/devices/system/cpu/cpu$i/cpufreq/cpuinfo_max_freq").readText().trim().toInt() }.getOrDefault(0)
        } ?: 0

        /** The width that goes with a height: 16:9, and a PAL DVD's 1024 (720 anamorphic pixels shown wide). */
        private fun widthFor(height: Int) = when {
            height >= 1088 -> 1920
            height >= 720 -> 1280
            else -> 1024
        }

        /**
         * [softwareVideo]: the app may decode video with its own FFmpeg (the phone app; not the TV's), within what
         * [slow] has seen it fail to keep up with.
         */
        @OptIn(UnstableApi::class)
        fun detect(context: Context, softwareVideo: Boolean = false, slow: SlowFormats? = null): DeviceCaps {
            val display = (context.getSystemService(Context.DISPLAY_SERVICE) as DisplayManager).getDisplay(Display.DEFAULT_DISPLAY)
            val hdrTypes = display?.hdrCapabilities?.supportedHdrTypes ?: intArrayOf()
            val hdr = buildList {
                if (Display.HdrCapabilities.HDR_TYPE_HDR10 in hdrTypes) add("hdr10")
                if (Display.HdrCapabilities.HDR_TYPE_HLG in hdrTypes) add("hlg")
                if (Build.VERSION.SDK_INT >= 29 && Display.HdrCapabilities.HDR_TYPE_HDR10_PLUS in hdrTypes) add("hdr10plus")
                if (Display.HdrCapabilities.HDR_TYPE_DOLBY_VISION in hdrTypes) add("dolby_vision")
            }

            val video = LinkedHashMap<String, VideoCap>()
            val audio = LinkedHashMap<String, AudioCap>()
            var softwareH264: VideoCap? = null
            for (info in MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos) {
                if (info.isEncoder) continue
                for (type in info.supportedTypes) {
                    val caps = runCatching { info.getCapabilitiesForType(type) }.getOrNull() ?: continue
                    VIDEO[type.lowercase()]?.let { codec ->
                        // A software decoder does not carry a film on a TV chipset, except H.264 at modest sizes.
                        if (isSoftware(info) && codec != "h264") return@let
                        val v = caps.videoCapabilities ?: return@let
                        val w = v.supportedWidths.upper; val h = v.supportedHeights.upper
                        val tenBit = caps.profileLevels.any {
                            it.profile == MediaCodecInfo.CodecProfileLevel.HEVCProfileMain10 && codec == "hevc" ||
                                it.profile == MediaCodecInfo.CodecProfileLevel.HEVCProfileMain10HDR10 && codec == "hevc" ||
                                it.profile == MediaCodecInfo.CodecProfileLevel.VP9Profile2 && codec == "vp9" ||
                                it.profile == MediaCodecInfo.CodecProfileLevel.AV1ProfileMain10 && codec == "av1"
                        }
                        val depths = if (tenBit) listOf(8, 10) else listOf(8)
                        val cap = VideoCap(codec, w, h, depths, if (tenBit) hdr.ifEmpty { null } else null)
                        // Android's own H.264 decoder only where the set has none of its own: on the reference TV it says
                        // 2048×2048 beside the hardware's 1920×1088 and decodes 1080p at 8 images/s (2026-11-27).
                        if (isSoftware(info)) {
                            val known = softwareH264
                            if (known == null || (known.max_width ?: 0) < w) softwareH264 = cap
                            return@let
                        }
                        val known = video[codec]
                        if (known == null || (known.max_width ?: 0) < w || (tenBit && known.bit_depths?.contains(10) != true)) video[codec] = cap
                    }
                    AUDIO[type.lowercase()]?.let { codec ->
                        val channels = caps.audioCapabilities?.maxInputChannelCount ?: 2
                        val known = audio[codec]
                        if (known == null || (known.max_channels ?: 0) < channels) audio[codec] = AudioCap(codec, channels)
                    }
                }
            }

            if ("h264" !in video) softwareH264?.let { video["h264"] = it }

            // Formats the set can pass on, compressed, to a sound bar or a receiver.
            val passthrough = AudioCapabilities.getCapabilities(context, AudioAttributes.DEFAULT, null)
            for ((encoding, codec, channels) in listOf(
                Triple(C.ENCODING_AC3, "ac3", 6), Triple(C.ENCODING_E_AC3, "eac3", 8), Triple(C.ENCODING_E_AC3_JOC, "eac3", 8),
                Triple(C.ENCODING_DTS, "dts", 6), Triple(C.ENCODING_DTS_HD, "dts", 8), Triple(C.ENCODING_DOLBY_TRUEHD, "truehd", 8),
            )) {
                if (passthrough.supportsEncoding(encoding)) {
                    val known = audio[codec]
                    if (known == null || (known.max_channels ?: 0) < channels) audio[codec] = AudioCap(codec, channels)
                }
            }
            // What the app's own FFmpeg reads (ADR 0042), when it carries one: Android mixes it down to the phone's sound.
            for ((codec, mime) in CarriedDecoders.audio()) {
                if (codec !in audio) audio[codec] = AudioCap(codec, 8)
            }
            // What the app's own FFmpeg decodes, within this phone's tier: the older formats from 576p, HEVC where the
            // hardware has none from 720p, and 10-bit H.264 beside the hardware's 8 bits only in the top tier (its
            // declaration keeps the hardware's size). SDR only: 10 bits become 8 for the screen.
            val softwareOnly = HashSet<String>()
            var h264TenBit = false
            val tier = if (softwareVideo) softwareTier(context) else 0
            if (tier > 0) {
                for (codec in CarriedDecoders.video()) {
                    val known = video[codec]
                    when {
                        // Ours also where the phone's own decoder stops smaller (the Pixel 9's MPEG-4 at 896 pixels): the
                        // larger of the two plays the file as it is.
                        codec in listOf("mpeg2video", "mpeg4", "vc1") && (known == null || (known.max_height ?: 0) < tier) ->
                            video[codec] = VideoCap(codec, widthFor(tier), tier, listOf(8), null).also { softwareOnly += codec }
                        known == null && codec == "hevc" && tier >= 720 ->
                            video[codec] = VideoCap(codec, widthFor(tier), tier, listOf(8, 10), null).also { softwareOnly += codec }
                        known != null && codec == "h264" && tier >= 1088 && known.bit_depths?.contains(10) != true -> {
                            video[codec] = known.copy(bit_depths = (known.bit_depths.orEmpty() + 10).distinct())
                            h264TenBit = true
                        }
                    }
                }
            }
            // Android's own software decoders where the phone has no hardware one: AV1 by dav1d (Android 12+, not the
            // slower libgav1) and VP9 by libvpx, within the same tier as our FFmpeg, and lowered the same way when real
            // playback shows them too slow (Media3Player watches every software decoder). A recent phone without an AV1
            // chip then plays AV1 as it is instead of having the server convert it. The TV never declares them.
            if (tier >= 720) {
                for (info in MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos) {
                    if (info.isEncoder || !isSoftware(info)) continue
                    for (type in info.supportedTypes) {
                        val codec = when {
                            type.equals("video/av01", true) && "dav1d" in info.name -> "av1"
                            type.equals("video/x-vnd.on2.vp9", true) -> "vp9"
                            else -> null
                        } ?: continue
                        if (codec in video) continue
                        val caps = runCatching { info.getCapabilitiesForType(type) }.getOrNull() ?: continue
                        val tenBit = caps.profileLevels.any {
                            it.profile == MediaCodecInfo.CodecProfileLevel.AV1ProfileMain10 && codec == "av1" ||
                                it.profile == MediaCodecInfo.CodecProfileLevel.VP9Profile2 && codec == "vp9"
                        }
                        video[codec] = VideoCap(codec, widthFor(tier), tier, if (tenBit) listOf(8, 10) else listOf(8), null)
                        softwareOnly += codec
                    }
                }
            }
            return DeviceCaps(video.values.toList(), audio.values.toList(), hdr, softwareOnly, h264TenBit, slow)
        }
    }
}
