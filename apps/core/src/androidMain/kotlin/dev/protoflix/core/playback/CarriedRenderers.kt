package dev.protoflix.core.playback

import android.content.Context
import android.os.Handler
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector

/**
 * The renderers with the decoders the app carries (ADR 0042), the sound apart (audit V1, zone 12): what Android does
 * not decode goes to FFmpeg in its isolated process (apps/ffmpeg-audio/isolated, IsolatedFfmpegAudioRenderer), never
 * in the app beside its token and its kept files. Media3's own FFmpeg audio renderer, which decodes in the app, is
 * left out. Video keeps the extension mode the caller sets: the phone's FFmpeg video decoder stays in the app.
 */
@UnstableApi
open class CarriedRenderers(context: Context) : DefaultRenderersFactory(context) {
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

    private companion object {
        const val ISOLATED = "androidx.media3.decoder.ffmpeg.IsolatedFfmpegAudioRenderer"

        /** Found by name, as the other carried decoders: an app built without them has none. */
        fun isolatedAudio(context: Context, handler: Handler, listener: AudioRendererEventListener, sink: AudioSink): Renderer? = runCatching {
            Class.forName(ISOLATED)
                .getConstructor(Context::class.java, Handler::class.java, AudioRendererEventListener::class.java, AudioSink::class.java)
                .newInstance(context, handler, listener, sink) as Renderer
        }.getOrNull()
    }
}
