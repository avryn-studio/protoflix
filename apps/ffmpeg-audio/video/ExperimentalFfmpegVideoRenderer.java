package androidx.media3.decoder.ffmpeg;

import static androidx.media3.exoplayer.DecoderReuseEvaluation.DISCARD_REASON_INITIALIZATION_DATA_CHANGED;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.DISCARD_REASON_MIME_TYPE_CHANGED;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.REUSE_RESULT_NO;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.REUSE_RESULT_YES_WITHOUT_RECONFIGURATION;

import android.os.Handler;
import android.view.Surface;
import androidx.annotation.Nullable;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.util.TraceUtil;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.CryptoConfig;
import androidx.media3.decoder.VideoDecoderOutputBuffer;
import androidx.media3.exoplayer.DecoderReuseEvaluation;
import androidx.media3.exoplayer.RendererCapabilities;
import androidx.media3.exoplayer.video.DecoderVideoRenderer;
import androidx.media3.exoplayer.video.VideoRendererEventListener;
import java.util.Objects;

/**
 * ProtoFlix's FFmpeg video renderer (ADR 0042). It takes the place of Media3's stub of the same name, which
 * DefaultRenderersFactory loads by that name in EXTENSION_RENDERER_MODE_ON: after Android's own decoders, so the
 * hardware keeps what it can do and this decodes what it cannot (H.264 10 bits, MPEG-2, MPEG-4 Part 2, VC-1).
 * Pictures go to the Surface as YV12, as with Media3's VP9 extension.
 */
@UnstableApi
public final class ExperimentalFfmpegVideoRenderer extends DecoderVideoRenderer {

  private static final String TAG = "ExperimentalFfmpegVideoRenderer";
  private static final int NUM_INPUT_BUFFERS = 4;
  private static final int NUM_OUTPUT_BUFFERS = 4;
  /** Grows when a sample is larger (direct replacement mode). */
  private static final int DEFAULT_INPUT_BUFFER_SIZE = 768 * 1024;
  /** As measured on a Pixel 9 Pro, 2 threads already decode HEVC 10 bits 1080p three times faster than real time. */
  private static final int MAX_THREADS = 4;
  /** The largest picture software decoding was measured for (1080p), either way round. */
  private static final int MAX_LONG_SIDE = 1920;
  private static final int MAX_SHORT_SIDE = 1088;

  @Nullable private FfmpegVideoDecoder decoder;

  public ExperimentalFfmpegVideoRenderer(
      long allowedJoiningTimeMs,
      @Nullable Handler eventHandler,
      @Nullable VideoRendererEventListener eventListener,
      int maxDroppedFramesToNotify) {
    super(allowedJoiningTimeMs, eventHandler, eventListener, maxDroppedFramesToNotify);
  }

  @Override
  public String getName() {
    return TAG;
  }

  @Override
  public final @RendererCapabilities.Capabilities int supportsFormat(Format format) {
    String mimeType = format.sampleMimeType;
    if (!MimeTypes.isVideo(mimeType) || !FfmpegLibrary.isAvailable()) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_TYPE);
    }
    if (!FfmpegVideoDecoder.supports(mimeType)) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_SUBTYPE);
    }
    if (format.cryptoType != C.CRYPTO_TYPE_NONE) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_DRM);
    }
    // Beyond what software decoding was measured for, or what the picture copy handles: said so, and a hardware
    // decoder that says the same is preferred (it comes first).
    if (exceeds(format)) {
      return RendererCapabilities.create(C.FORMAT_EXCEEDS_CAPABILITIES, ADAPTIVE_SEAMLESS, TUNNELING_NOT_SUPPORTED);
    }
    return RendererCapabilities.create(C.FORMAT_HANDLED, ADAPTIVE_SEAMLESS, TUNNELING_NOT_SUPPORTED);
  }

  /** Larger than 1080p, deeper than 10 bits, or 4:4:4 (H.264 High 4:4:4, HEVC range extensions). */
  static boolean exceeds(Format format) {
    int longSide = Math.max(format.width, format.height);
    int shortSide = Math.min(format.width, format.height);
    if (longSide > MAX_LONG_SIDE || shortSide > MAX_SHORT_SIDE) {
      return true;
    }
    if (format.colorInfo != null && format.colorInfo.lumaBitdepth != Format.NO_VALUE && format.colorInfo.lumaBitdepth > 10) {
      return true;
    }
    String codecs = format.codecs;
    if (codecs == null) {
      return false;
    }
    // avc1.PPCCLL: profile_idc 244 (High 4:4:4 Predictive) or 44 (CAVLC 4:4:4).
    if ((codecs.startsWith("avc1.") || codecs.startsWith("avc3.")) && codecs.length() >= 7) {
      try {
        int profile = Integer.parseInt(codecs.substring(5, 7), 16);
        return profile == 244 || profile == 44;
      } catch (NumberFormatException e) {
        return false;
      }
    }
    // hvc1.[A-C]P...: general_profile_idc 4 is the range extensions (4:2:2 and 4:4:4, 12 bits).
    if (codecs.startsWith("hvc1.") || codecs.startsWith("hev1.")) {
      String rest = codecs.substring(5);
      int dot = rest.indexOf('.');
      String profile = (dot < 0 ? rest : rest.substring(0, dot)).replaceFirst("^[A-Ca-c]", "");
      return profile.equals("4");
    }
    return false;
  }

  @Override
  protected FfmpegVideoDecoder createDecoder(Format format, @Nullable CryptoConfig cryptoConfig)
      throws FfmpegDecoderException {
    TraceUtil.beginSection("createFfmpegVideoDecoder");
    int inputSize = format.maxInputSize != Format.NO_VALUE ? format.maxInputSize : DEFAULT_INPUT_BUFFER_SIZE;
    int threads = Math.max(1, Math.min(MAX_THREADS, Runtime.getRuntime().availableProcessors()));
    FfmpegVideoDecoder decoder = new FfmpegVideoDecoder(NUM_INPUT_BUFFERS, NUM_OUTPUT_BUFFERS, inputSize, threads, format);
    this.decoder = decoder;
    TraceUtil.endSection();
    return decoder;
  }

  @Override
  protected void renderOutputBufferToSurface(VideoDecoderOutputBuffer outputBuffer, Surface surface)
      throws FfmpegDecoderException {
    FfmpegVideoDecoder decoder = this.decoder;
    if (decoder == null) {
      throw new FfmpegDecoderException("Failed to render output buffer to surface: decoder is not initialized.");
    }
    decoder.renderToSurface(outputBuffer, surface);
    outputBuffer.release();
  }

  @Override
  protected void setDecoderOutputMode(@C.VideoOutputMode int outputMode) {
    if (decoder != null) {
      decoder.setOutputMode(outputMode);
    }
  }

  @Override
  protected DecoderReuseEvaluation canReuseDecoder(String decoderName, Format oldFormat, Format newFormat) {
    if (!Objects.equals(oldFormat.sampleMimeType, newFormat.sampleMimeType)) {
      return new DecoderReuseEvaluation(
          decoderName, oldFormat, newFormat, REUSE_RESULT_NO, DISCARD_REASON_MIME_TYPE_CHANGED);
    }
    // The set-up was given to FFmpeg when it opened: new parameter sets need a new decoder.
    if (!oldFormat.initializationDataEquals(newFormat)) {
      return new DecoderReuseEvaluation(
          decoderName, oldFormat, newFormat, REUSE_RESULT_NO, DISCARD_REASON_INITIALIZATION_DATA_CHANGED);
    }
    return new DecoderReuseEvaluation(
        decoderName, oldFormat, newFormat, REUSE_RESULT_YES_WITHOUT_RECONFIGURATION, /* discardReasons= */ 0);
  }
}
