package dev.protoflix.core.playback

import androidx.media3.common.C
import androidx.media3.common.audio.AudioProcessor.AudioFormat
import androidx.media3.common.audio.BaseAudioProcessor
import androidx.media3.common.util.UnstableApi
import java.nio.ByteBuffer
import java.nio.ByteOrder

/**
 * Brings a decoded sound of 3 to 8 channels down to stereo before the set gets it, once [on]. Some sets claim 5.1 and
 * then refuse to open six channels (a Xiaomi TV and its AAC 5.1, 2026-11-20): the player then tries this here, before
 * asking the server to convert the sound. A sound passed through to an amplifier is not decoded and never comes here.
 *
 * The usual downmix: centre and surrounds at -3 dB on their side, no LFE, the whole scaled so that nothing clips.
 */
@UnstableApi
class StereoDownmix : BaseAudioProcessor() {
    private var left = FloatArray(0)
    private var right = FloatArray(0)

    override fun onConfigure(input: AudioFormat): AudioFormat {
        val weights = WEIGHTS[input.channelCount]
        if (!on || weights == null) return AudioFormat.NOT_SET
        if (input.encoding != C.ENCODING_PCM_16BIT && input.encoding != C.ENCODING_PCM_FLOAT) return AudioFormat.NOT_SET
        val l = weights.sumOf { it.first.toDouble() }.toFloat()
        val r = weights.sumOf { it.second.toDouble() }.toFloat()
        left = FloatArray(weights.size) { weights[it].first / l }
        right = FloatArray(weights.size) { weights[it].second / r }
        return AudioFormat(input.sampleRate, 2, input.encoding)
    }

    override fun queueInput(input: ByteBuffer) {
        val channels = inputAudioFormat.channelCount
        val float = inputAudioFormat.encoding == C.ENCODING_PCM_FLOAT
        val size = if (float) 4 else 2
        val frames = input.remaining() / (channels * size)
        val out = replaceOutputBuffer(frames * 2 * size)
        val src = input.order(ByteOrder.nativeOrder())
        repeat(frames) {
            var l = 0f
            var r = 0f
            for (c in 0 until channels) {
                val v = if (float) src.float else src.short.toFloat()
                l += v * left[c]
                r += v * right[c]
            }
            if (float) {
                out.putFloat(l)
                out.putFloat(r)
            } else {
                out.putShort(l.coerceIn(-32768f, 32767f).toInt().toShort())
                out.putShort(r.coerceIn(-32768f, 32767f).toInt().toShort())
            }
        }
        input.position(input.limit())
        out.flip()
    }

    companion object {
        /**
         * Learned for the app's run: once stereo saved a sound on this set, every film after it starts in stereo
         * instead of failing first. Read when the sound is set up, so a change takes effect at the next prepare.
         */
        @Volatile var on = false

        private const val H = 0.7071f

        /** (left, right) weight of each channel, in Android's order for that many channels. */
        private val WEIGHTS: Map<Int, List<Pair<Float, Float>>> = mapOf(
            // FL FR FC
            3 to listOf(1f to 0f, 0f to 1f, H to H),
            // FL FR BL BR
            4 to listOf(1f to 0f, 0f to 1f, H to 0f, 0f to H),
            // FL FR FC BL BR
            5 to listOf(1f to 0f, 0f to 1f, H to H, H to 0f, 0f to H),
            // FL FR FC LFE BL BR
            6 to listOf(1f to 0f, 0f to 1f, H to H, 0f to 0f, H to 0f, 0f to H),
            // FL FR FC LFE BC SL SR
            7 to listOf(1f to 0f, 0f to 1f, H to H, 0f to 0f, 0.5f to 0.5f, H to 0f, 0f to H),
            // FL FR FC LFE BL BR SL SR
            8 to listOf(1f to 0f, 0f to 1f, H to H, 0f to 0f, H to 0f, 0f to H, H to 0f, 0f to H),
        )
    }
}
