package dev.protoflix.core.playback

/**
 * What to try here after the sound failed, before the server converts it: "stereo", "ffmpeg", or null for the server.
 * Once FFmpeg's own decoder failed (its isolated process did not start, or it could not read the track), neither
 * helps: the sink's stereo comes after the decoder, and FFmpeg is what failed. Each useless try cost the 5 s the app
 * waits for the isolated process: a DTS-HD film waited 3 tries, about 18 s, before the server converted it (2026-12-06).
 */
fun audioRetryStep(channels: Int, stereoOn: Boolean, ffmpegTried: Boolean, ffmpegDecodes: Boolean, ffmpegDecoderFailed: Boolean): String? = when {
    ffmpegDecoderFailed -> null
    !stereoOn && channels > 2 -> "stereo"
    !ffmpegTried && ffmpegDecodes -> "ffmpeg"
    else -> null
}
