package dev.protoflix.core.playback

import android.os.Build

/**
 * The decoders an app carries itself (ADR 0042): Media3's FFmpeg extension and ProtoFlix's video decoder beside it,
 * when the app was built with them. Found by
 * reflection, so that an app without it builds and runs as before; each format is asked of the library, which says
 * what it was built with.
 */
internal object CarriedDecoders {
    private const val LIBRARY = "androidx.media3.decoder.ffmpeg.FfmpegLibrary"

    /** Server codec names and the MIME types the library is asked for. */
    private val AUDIO = listOf(
        "ac3" to "audio/ac3", "eac3" to "audio/eac3", "dts" to "audio/vnd.dts", "truehd" to "audio/true-hd",
        "flac" to "audio/flac", "alac" to "audio/alac", "mp2" to "audio/mpeg-L2",
    )

    /** The audio formats the carried FFmpeg reads; empty without it. */
    fun audio(): List<Pair<String, String>> = runCatching {
        val lib = Class.forName(LIBRARY)
        val available = lib.getMethod("isAvailable").invoke(null) as Boolean
        if (!available) return@runCatching emptyList()
        val supports = lib.getMethod("supportsFormat", String::class.java)
        AUDIO.filter { (_, mime) -> supports.invoke(null, mime) as Boolean }
    }.getOrDefault(emptyList())

    /** ProtoFlix's video decoder, in the same library; server codec names and MIME types. */
    private const val VIDEO_DECODER = "androidx.media3.decoder.ffmpeg.FfmpegVideoDecoder"
    private val VIDEO = listOf(
        "h264" to "video/avc", "hevc" to "video/hevc", "mpeg2video" to "video/mpeg2", "mpeg4" to "video/mp4v-es",
        "vc1" to "video/wvc1",
    )

    /** The server's name for a video MIME type the carried FFmpeg decodes, or null. */
    fun videoCodec(mimeType: String?): String? = VIDEO.firstOrNull { it.second == mimeType }?.first

    /** Names our decoders start with, as Media3 reports the decoder in use. */
    const val VIDEO_DECODER_NAME = "ffmpeg-"

    /**
     * The video formats the carried FFmpeg decodes; empty without it, and on Android 8.0: FFmpeg decodes pictures in
     * an isolated process (IsolatedFfmpegVideoRenderer), which hands them back through SharedMemory, API 27.
     */
    fun video(): List<String> = if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O_MR1) emptyList() else runCatching {
        val supports = Class.forName(VIDEO_DECODER).getDeclaredMethod("supports", String::class.java).apply { isAccessible = true }
        VIDEO.filter { (_, mime) -> supports.invoke(null, mime) as Boolean }.map { it.first }
    }.getOrDefault(emptyList())
}
