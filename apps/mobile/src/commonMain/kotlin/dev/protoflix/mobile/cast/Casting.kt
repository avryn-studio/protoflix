package dev.protoflix.mobile.cast

import dev.protoflix.core.api.AudioCap
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.VideoCap
import dev.protoflix.core.playback.MediaPlayer
import kotlinx.coroutines.flow.StateFlow

/** A Cast receiver of the local network: a Chromecast, a Google TV, a TV with Cast built in. */
data class CastDevice(val id: String, val name: String, val model: String, val host: String, val port: Int)

/**
 * Sending a film to a Cast receiver (idea 4 of docs/mobile/idees.md): the receiver plays the server's address itself,
 * the phone is its remote. The player handed by [player] stands for the receiver under [dev.protoflix.core.playback.Playback],
 * which opens the session, follows the position and tells the server, as for the phone's own player.
 */
interface Casting {
    /** The receivers found since [look] started, by name. */
    val devices: StateFlow<List<CastDevice>>

    /** Looks for receivers until the returned function is called. */
    fun look(): () -> Unit

    /** A player that plays on [device]; [title], read as each film is sent, shows on the TV. Released, it stops the receiver's player. */
    fun player(device: CastDevice, title: () -> String?): MediaPlayer

    /** Sets the receiver's volume, 0 to 1, as its remote would. */
    fun setVolume(player: MediaPlayer, level: Double) {}

    /** The receiver's volume, 0 to 1, once it said it. */
    fun volume(player: MediaPlayer): StateFlow<Double?>? = null
}

/**
 * What a Cast receiver plays, for the server (profile chromecast@1): H.264 up to 1080p and AAC everywhere; HEVC, VP9 and
 * HDR only on Google's own 4K receivers (a Chromecast Ultra, a Chromecast with Google TV), by the model they announce.
 * Any other model gets the first, which every receiver plays: the server converts the rest. A TV with Cast built in may
 * say "4K" and still not decode HEVC in the receiver (the reference Hyundai, 2026-12-11): [withoutCodecs], what failed
 * during this visit, is taken off too.
 */
fun castCapabilities(model: String, withoutCodecs: Set<String> = emptySet()): Capabilities {
    val m = model.lowercase()
    val uhd = UHD_WORDS.any { it in m }
    val video = buildList {
        add(VideoCap("h264", 1920, 1080, listOf(8)))
        if (uhd) {
            add(VideoCap("hevc", 3840, 2160, listOf(8, 10), listOf("hdr10", "hlg")))
            add(VideoCap("vp9", 3840, 2160, listOf(8, 10), listOf("hdr10", "hlg")))
        }
    }
    // Stereo: a TV with Cast built in refused 6-channel AAC in the receiver; the server mixes down.
    val audio = listOf(AudioCap("aac", 2), AudioCap("mp3", 2), AudioCap("opus", 2), AudioCap("vorbis", 2), AudioCap("flac", 2))
    return Capabilities(
        profile = "chromecast@1",
        containers = listOf("mp4", "webm"),
        // H.264 and AAC stay: they are what the server converts into.
        video = video.filter { it.codec == "h264" || it.codec !in withoutCodecs },
        audio = audio.filter { it.codec == "aac" || it.codec !in withoutCodecs },
    )
}

private val UHD_WORDS = listOf("chromecast ultra", "google tv")
