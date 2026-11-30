package androidx.media3.decoder.ffmpeg;

import android.view.Surface;
import androidx.annotation.Nullable;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.decoder.SimpleDecoder;
import androidx.media3.decoder.VideoDecoderOutputBuffer;
import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;

/**
 * ProtoFlix's FFmpeg video decoder (ADR 0042), in Media3's package so that Media3 finds the renderer by its name.
 * Its native half is {@code ffmpeg_video_jni.cc}, in libffmpegJNI.so. FFmpeg reorders pictures: each input gives
 * back the oldest picture ready, with its own time, or none while FFmpeg fills its pipeline. The last few pictures
 * of a stream stay in FFmpeg (Media3's SimpleDecoder does not drain at the end): a fraction of a second of credits.
 */
@UnstableApi
final class FfmpegVideoDecoder
    extends SimpleDecoder<DecoderInputBuffer, VideoDecoderOutputBuffer, FfmpegDecoderException> {

  // Match ffmpeg_video_jni.cc.
  private static final int OK = 0;
  private static final int NO_FRAME = 1;
  private static final int DAMAGED = -2;

  private final long context;
  private final String codecName;
  private volatile @C.VideoOutputMode int outputMode;

  FfmpegVideoDecoder(int numInputBuffers, int numOutputBuffers, int initialInputBufferSize, int threads, Format format)
      throws FfmpegDecoderException {
    super(new DecoderInputBuffer[numInputBuffers], new VideoDecoderOutputBuffer[numOutputBuffers]);
    // SimpleDecoder has started its thread: every refusal below stops it (release) before saying why.
    String name = codecName(format.sampleMimeType);
    codecName = name != null ? name : "none";
    context = name != null && FfmpegLibrary.isAvailable() ? nativeInit(name, extraData(format), threads) : 0;
    if (context == 0) {
      release();
      throw new FfmpegDecoderException("Failed to initialize the FFmpeg video decoder for " + format.sampleMimeType);
    }
    setInitialInputBufferSize(initialInputBufferSize);
  }

  /** FFmpeg's decoder for a MIME type, or null. Not every MIME type Media3 knows: those the app declares. */
  @Nullable
  static String codecName(@Nullable String mimeType) {
    if (mimeType == null) {
      return null;
    }
    switch (mimeType) {
      case MimeTypes.VIDEO_H264:
        return "h264";
      case MimeTypes.VIDEO_H265:
        return "hevc";
      case MimeTypes.VIDEO_MPEG2:
        return "mpeg2video";
      case MimeTypes.VIDEO_MP4V:
        return "mpeg4";
      case MimeTypes.VIDEO_VC1:
        return "vc1";
      default:
        return null;
    }
  }

  /** Whether the library was built with the decoder for this MIME type. */
  static boolean supports(@Nullable String mimeType) {
    String name = codecName(mimeType);
    return name != null && FfmpegLibrary.isAvailable() && nativeHasDecoder(name);
  }

  /**
   * The codec's set-up as FFmpeg reads it. Media3 gives H.264 and HEVC parameter sets with start codes, and samples
   * with start codes too: laid end to end they are what FFmpeg's decoders read. MPEG-2 and VC-1 give their sequence
   * header, MPEG-4 Part 2 its VOL header, which FFmpeg also reads as they are.
   */
  @Nullable
  private static byte[] extraData(Format format) {
    if (format.initializationData.isEmpty()) {
      return null;
    }
    ByteArrayOutputStream out = new ByteArrayOutputStream();
    for (byte[] part : format.initializationData) {
      out.write(part, 0, part.length);
    }
    return out.toByteArray();
  }

  @Override
  public String getName() {
    return "ffmpeg-" + codecName + "-" + FfmpegLibrary.getVersion();
  }

  @Override
  protected DecoderInputBuffer createInputBuffer() {
    return new DecoderInputBuffer(DecoderInputBuffer.BUFFER_REPLACEMENT_MODE_DIRECT);
  }

  @Override
  protected VideoDecoderOutputBuffer createOutputBuffer() {
    return new VideoDecoderOutputBuffer(this::releaseOutputBuffer);
  }

  @Override
  protected FfmpegDecoderException createUnexpectedDecodeException(Throwable error) {
    return new FfmpegDecoderException("Unexpected decode error", error);
  }

  @Override
  @Nullable
  protected FfmpegDecoderException decode(
      DecoderInputBuffer inputBuffer, VideoDecoderOutputBuffer outputBuffer, boolean reset) {
    if (reset) {
      nativeFlush(context);
    }
    ByteBuffer data = inputBuffer.data;
    int result = data == null ? DAMAGED : nativeDecode(context, data, data.limit(), inputBuffer.timeUs);
    if (result != OK && result != DAMAGED) {
      return new FfmpegDecoderException("FFmpeg video decode error (" + codecName + ")");
    }
    outputBuffer.init(inputBuffer.timeUs, outputMode, /* supplementalData= */ null);
    int got = nativeGetFrame(context, outputBuffer);
    if (got == NO_FRAME) {
      outputBuffer.shouldBeSkipped = true;
    } else if (got != OK) {
      return new FfmpegDecoderException("FFmpeg video picture error (" + codecName + ")");
    } else {
      // SimpleDecoder judged by the input's time; the picture has its own once reordered.
      outputBuffer.shouldBeSkipped = !isAtLeastOutputStartTimeUs(outputBuffer.timeUs);
      outputBuffer.format = inputBuffer.format;
    }
    return null;
  }

  @Override
  public void release() {
    super.release();
    if (context != 0) {
      nativeClose(context);
    }
  }

  void setOutputMode(@C.VideoOutputMode int outputMode) {
    this.outputMode = outputMode;
  }

  void renderToSurface(VideoDecoderOutputBuffer outputBuffer, Surface surface) throws FfmpegDecoderException {
    if (nativeRender(context, surface, outputBuffer) != 0) {
      throw new FfmpegDecoderException("Failed to render the picture to the surface.");
    }
  }

  private static native boolean nativeHasDecoder(String name);

  private native long nativeInit(String name, @Nullable byte[] extraData, int threads);

  private native void nativeFlush(long context);

  private native int nativeDecode(long context, ByteBuffer data, int size, long timeUs);

  private native int nativeGetFrame(long context, VideoDecoderOutputBuffer outputBuffer);

  private native int nativeRender(long context, Surface surface, VideoDecoderOutputBuffer outputBuffer);

  private native void nativeClose(long context);
}
