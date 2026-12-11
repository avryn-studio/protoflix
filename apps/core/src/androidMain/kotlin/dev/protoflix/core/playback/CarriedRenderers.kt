package dev.protoflix.core.playback

import android.content.Context
import android.os.Handler
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.video.VideoRendererEventListener

/**
 * The renderers with the decoders the app carries (ADR 0042), apart from the app: what Android does not decode goes to
 * FFmpeg in isolated processes (apps/ffmpeg-audio/isolated: IsolatedFfmpegAudioRenderer for the sound, audit V1 zone
 * 12; IsolatedFfmpegVideoRenderer for the pictures, idea 5 of docs/mobile/idees.md), never in the app beside its token
 * and its kept files. Media3's own FFmpeg renderers, which decode in the app, are left out.
 */
@UnstableApi
open class CarriedRenderers(
    context: Context,
    /** The app's own video decoders (the phone's FFmpeg); the TV takes none: the server converts what the set cannot. */
    private val videoExtensions: Boolean = true,
    /** The sound's sink, when the caller makes its own (the TV's: stereo on demand, a delay for its sound bar). */
    private val sink: ((Context, Boolean, Boolean) -> AudioSink)? = null,
) : DefaultRenderersFactory(context) {
    override fun buildVideoRenderers(
        context: Context, extensionRendererMode: Int, mediaCodecSelector: MediaCodecSelector, enableDecoderFallback: Boolean,
        eventHandler: Handler, eventListener: VideoRendererEventListener, allowedVideoJoiningTimeMs: Long, out: ArrayList<Renderer>,
    ) {
        super.buildVideoRenderers(
            context, EXTENSION_RENDERER_MODE_OFF, mediaCodecSelector, enableDecoderFallback, eventHandler, eventListener,
            allowedVideoJoiningTimeMs, out,
        )
        if (!videoExtensions || extensionRendererMode == EXTENSION_RENDERER_MODE_OFF) return
        isolatedVideo(context, allowedVideoJoiningTimeMs, eventHandler, eventListener)?.let {
            if (extensionRendererMode == EXTENSION_RENDERER_MODE_PREFER) out.add(0, it) else out += it
        }
    }

    override fun buildAudioSink(context: Context, enableFloatOutput: Boolean, enableAudioTrackPlaybackParams: Boolean): AudioSink? =
        sink?.invoke(context, enableFloatOutput, enableAudioTrackPlaybackParams)
            ?: super.buildAudioSink(context, enableFloatOutput, enableAudioTrackPlaybackParams)

    override fun buildAudioRenderers(
        context: Context, extensionRendererMode: Int, mediaCodecSelector: MediaCodecSelector, enableDecoderFallback: Boolean,
        audioSink: AudioSink, eventHandler: Handler, eventListener: AudioRendererEventListener, out: ArrayList<Renderer>,
    ) {
        super.buildAudioRenderers(context, EXTENSION_RENDERER_MODE_OFF, mediaCodecSelector, enableDecoderFallback, audioSink, eventHandler, eventListener, out)
        if (extensionRendererMode == EXTENSION_RENDERER_MODE_OFF) return
        isolatedAudio(context, eventHandler, eventListener, audioSink)?.let {
            if (extensionRendererMode == EXTENSION_RENDERER_MODE_PREFER) out.add(0, it) else out += it
        }
    }

    internal companion object {
        const val ISOLATED_VIDEO = "androidx.media3.decoder.ffmpeg.IsolatedFfmpegVideoRenderer"

        /** As Media3's own extension renderers: up to 50 pictures dropped before it says so. */
        private const val MAX_DROPPED_FRAMES_TO_NOTIFY = 50

        /** The isolated FFmpeg video renderer, found by name: an app built without it has none. */
        fun isolatedVideo(context: Context, joiningMs: Long, handler: Handler, listener: VideoRendererEventListener): Renderer? = runCatching {
            Class.forName(ISOLATED_VIDEO)
                .getConstructor(Context::class.java, Long::class.javaPrimitiveType, Handler::class.java, VideoRendererEventListener::class.java, Int::class.javaPrimitiveType)
                .newInstance(context, joiningMs, handler, listener, MAX_DROPPED_FRAMES_TO_NOTIFY) as Renderer
        }.getOrNull()

        /** The name the isolated FFmpeg renderer gives itself. */
        const val ISOLATED_NAME = "IsolatedFfmpegAudioRenderer"
        const val ISOLATED = "androidx.media3.decoder.ffmpeg.IsolatedFfmpegAudioRenderer"

        /** Found by name, as the other carried decoders: an app built without them has none. */
        fun isolatedAudio(context: Context, handler: Handler, listener: AudioRendererEventListener, sink: AudioSink): Renderer? = runCatching {
            Class.forName(ISOLATED)
                .getConstructor(Context::class.java, Handler::class.java, AudioRendererEventListener::class.java, AudioSink::class.java)
                .newInstance(context, handler, listener, sink) as Renderer
        }.getOrNull()
    }
}
