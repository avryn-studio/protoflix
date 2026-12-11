package androidx.media3.decoder.ffmpeg;

import static androidx.media3.exoplayer.DecoderReuseEvaluation.DISCARD_REASON_INITIALIZATION_DATA_CHANGED;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.DISCARD_REASON_MIME_TYPE_CHANGED;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.REUSE_RESULT_NO;
import static androidx.media3.exoplayer.DecoderReuseEvaluation.REUSE_RESULT_YES_WITHOUT_RECONFIGURATION;

import android.annotation.SuppressLint;
import android.content.Context;
import android.os.Build;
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
 * {@link ExperimentalFfmpegVideoRenderer} with its decoding and drawing moved to {@link IsolatedVideoService} (idea 5
 * of docs/mobile/idees.md, after the sound's audit V1 zone 12). Formats, limits and the place after Android's own
 * decoders are the same: only where FFmpeg runs changes. The app loads the library to ask what it supports and to copy
 * finished pictures to the screen, and never gives it a sample. When each picture shows is still decided here, by
 * Media3. Android 8.0 has no shared memory to pass (SharedMemory is API 27): there, the server converts.
 */
@UnstableApi
public final class IsolatedFfmpegVideoRenderer extends DecoderVideoRenderer {

  private static final String TAG = "IsolatedFfmpegVideoRenderer";
  private static final int NUM_INPUT_BUFFERS = 4;
  private static final int NUM_OUTPUT_BUFFERS = 4;
  private static final int DEFAULT_INPUT_BUFFER_SIZE = 768 * 1024;
  /** As measured on a Pixel 9 Pro, 2 threads already decode HEVC 10 bits 1080p three times faster than real time. */
  private static final int MAX_THREADS = 4;

  private final IsolatedBinding binding;
  @Nullable private IsolatedFfmpegVideoDecoder decoder;

  public IsolatedFfmpegVideoRenderer(
      Context context,
      long allowedJoiningTimeMs,
      @Nullable Handler eventHandler,
      @Nullable VideoRendererEventListener eventListener,
      int maxDroppedFramesToNotify) {
    super(allowedJoiningTimeMs, eventHandler, eventListener, maxDroppedFramesToNotify);
    binding = IsolatedVideo.get(context);
  }

  @Override
  public String getName() {
    return TAG;
  }

  @Override
  public final @RendererCapabilities.Capabilities int supportsFormat(Format format) {
    String mimeType = format.sampleMimeType;
    if (Build.VERSION.SDK_INT < 27 || !MimeTypes.isVideo(mimeType) || !FfmpegLibrary.isAvailable()) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_TYPE);
    }
    if (!FfmpegVideoDecoder.supports(mimeType)) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_SUBTYPE);
    }
    if (format.cryptoType != C.CRYPTO_TYPE_NONE) {
      return RendererCapabilities.create(C.FORMAT_UNSUPPORTED_DRM);
    }
    if (ExperimentalFfmpegVideoRenderer.exceeds(format)
        || IsolatedVideo.pictureSize(Math.max(0, format.width), Math.max(0, format.height)) > IsolatedVideo.SLOT_SIZE) {
      return RendererCapabilities.create(C.FORMAT_EXCEEDS_CAPABILITIES, ADAPTIVE_SEAMLESS, TUNNELING_NOT_SUPPORTED);
    }
    return RendererCapabilities.create(C.FORMAT_HANDLED, ADAPTIVE_SEAMLESS, TUNNELING_NOT_SUPPORTED);
  }

  /** Called only for a format {@link #supportsFormat} took: Android 8.1 or later. */
  @SuppressLint("NewApi")
  @Override
  protected IsolatedFfmpegVideoDecoder createDecoder(Format format, @Nullable CryptoConfig cryptoConfig)
      throws FfmpegDecoderException {
    TraceUtil.beginSection("createIsolatedFfmpegVideoDecoder");
    try {
      int inputSize = format.maxInputSize != Format.NO_VALUE ? format.maxInputSize : DEFAULT_INPUT_BUFFER_SIZE;
      int threads = Math.max(1, Math.min(MAX_THREADS, Runtime.getRuntime().availableProcessors()));
      IsolatedFfmpegVideoDecoder decoder =
          new IsolatedFfmpegVideoDecoder(binding, NUM_INPUT_BUFFERS, NUM_OUTPUT_BUFFERS, inputSize, threads, format);
      this.decoder = decoder;
      return decoder;
    } finally {
      TraceUtil.endSection();
    }
  }

  /** There is a decoder only from Android 8.1 ({@link #createDecoder}). */
  @SuppressLint("NewApi")
  @Override
  protected void renderOutputBufferToSurface(VideoDecoderOutputBuffer outputBuffer, Surface surface)
      throws FfmpegDecoderException {
    IsolatedFfmpegVideoDecoder decoder = this.decoder;
    if (decoder == null) {
      throw new FfmpegDecoderException("Failed to render output buffer to surface: decoder is not initialized.");
    }
    try {
      decoder.renderToSurface(outputBuffer, surface);
    } finally {
      outputBuffer.release();
    }
  }

  /** There is a decoder only from Android 8.1 ({@link #createDecoder}). */
  @SuppressLint("NewApi")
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
