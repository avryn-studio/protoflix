package androidx.media3.decoder.ffmpeg;

import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;
import android.os.SharedMemory;
import android.system.ErrnoException;
import android.view.Surface;
import androidx.annotation.Nullable;
import androidx.annotation.RequiresApi;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.decoder.SimpleDecoder;
import androidx.media3.decoder.VideoDecoderOutputBuffer;
import java.nio.ByteBuffer;
import java.util.IdentityHashMap;
import java.util.Map;

/**
 * The player's side of a decoder in {@link IsolatedVideoService}: each compressed sample crosses to that process, which
 * writes the picture into a slot of memory shared with the app, one per output buffer; only its time and size come
 * back. The app copies it to the screen with the same native code as before, given no film data: FFmpeg's decoders
 * read nothing in the app. A process that died fails the pictures like a decoder error would: the server converts.
 */
@UnstableApi
@RequiresApi(27)
final class IsolatedFfmpegVideoDecoder
    extends SimpleDecoder<DecoderInputBuffer, VideoDecoderOutputBuffer, FfmpegDecoderException> {

  private final IsolatedBinding binding;
  private final IBinder session;
  private final String name;
  private final String mimeType;
  private volatile @C.VideoOutputMode int outputMode;
  /** The output buffers' slots, made as each is first filled: SimpleDecoder makes the buffers before this exists. */
  private final Map<VideoDecoderOutputBuffer, Integer> slotOf = new IdentityHashMap<>();
  private final SharedMemory[] shared = new SharedMemory[IsolatedVideo.MAX_SLOTS];
  private final ByteBuffer[] slots = new ByteBuffer[IsolatedVideo.MAX_SLOTS];
  private byte[] sample = new byte[0];
  /** Only copies a finished picture into the window ({@link FfmpegVideoDecoder#renderToSurface}): never decodes. */
  @Nullable private FfmpegVideoDecoder drawer;

  IsolatedFfmpegVideoDecoder(
      IsolatedBinding binding, int numInputBuffers, int numOutputBuffers, int initialInputBufferSize, int threads,
      Format format)
      throws FfmpegDecoderException {
    super(new DecoderInputBuffer[numInputBuffers], new VideoDecoderOutputBuffer[numOutputBuffers]);
    this.binding = binding;
    this.mimeType = String.valueOf(format.sampleMimeType);
    if (numOutputBuffers > IsolatedVideo.MAX_SLOTS) {
      super.release();
      throw new FfmpegDecoderException("Isolated video decoder: too many output buffers");
    }
    IBinder service;
    try {
      service = binding.acquire();
    } catch (FfmpegDecoderException e) {
      super.release();
      throw e;
    }
    Parcel data = Parcel.obtain();
    Parcel reply = Parcel.obtain();
    try {
      data.writeInterfaceToken(IsolatedVideo.DESCRIPTOR);
      data.writeString(format.sampleMimeType);
      data.writeInt(threads);
      data.writeInt(initialInputBufferSize);
      data.writeInt(format.initializationData.size());
      for (byte[] init : format.initializationData) {
        data.writeByteArray(init);
      }
      service.transact(IsolatedVideo.OPEN, data, reply, 0);
      if (reply.readInt() != 1) {
        throw new FfmpegDecoderException("Isolated video decoder: " + reply.readString());
      }
      session = reply.readStrongBinder();
      name = reply.readString() + "-isolated";
    } catch (RemoteException e) {
      binding.release();
      super.release();
      throw new FfmpegDecoderException("Isolated video decoder: process gone", e);
    } catch (FfmpegDecoderException | RuntimeException e) {
      binding.release();
      super.release();
      throw e;
    } finally {
      data.recycle();
      reply.recycle();
    }
    setInitialInputBufferSize(initialInputBufferSize);
  }

  /** "ffmpeg-<codec>-isolated": the app knows its decoders by the "ffmpeg-" they start with. */
  @Override
  public String getName() {
    return name;
  }

  @Override
  protected DecoderInputBuffer createInputBuffer() {
    return new DecoderInputBuffer(DecoderInputBuffer.BUFFER_REPLACEMENT_MODE_NORMAL);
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
    ByteBuffer input = inputBuffer.data;
    int size = input == null ? 0 : input.limit();
    if (size > IsolatedVideo.MAX_SAMPLE) {
      return new FfmpegDecoderException("Isolated video decoder: sample too large");
    }
    int chunk = Math.min(size, IsolatedVideo.PART_SIZE);
    if (sample.length < chunk) {
      sample = new byte[chunk];
    }
    if (input != null) {
      input.position(0);
    }
    try {
      // All but the last piece first: one call stays well under Binder's buffer.
      int sent = 0;
      while (size - sent > IsolatedVideo.PART_SIZE) {
        input.get(sample, 0, IsolatedVideo.PART_SIZE);
        Parcel data = Parcel.obtain();
        Parcel reply = Parcel.obtain();
        try {
          data.writeByteArray(sample, 0, IsolatedVideo.PART_SIZE);
          session.transact(IsolatedVideo.PART, data, reply, 0);
          if (reply.readInt() == IsolatedVideo.FAILED) {
            return new FfmpegDecoderException("Isolated video decoder: sample refused");
          }
        } finally {
          data.recycle();
          reply.recycle();
        }
        sent += IsolatedVideo.PART_SIZE;
      }
      int last = size - sent;
      if (last > 0) {
        input.get(sample, 0, last);
      }
      Integer known = slotOf.get(outputBuffer);
      int slot = known != null ? known : newSlot(outputBuffer);
      Parcel data = Parcel.obtain();
      Parcel reply = Parcel.obtain();
      try {
        data.writeInt(reset ? 1 : 0);
        data.writeLong(inputBuffer.timeUs);
        data.writeInt(outputMode);
        data.writeInt(slot);
        if (known == null) {
          // A slot crosses once; the process keeps it mapped until the decoder closes.
          data.writeInt(1);
          shared[slot].writeToParcel(data, 0);
        } else {
          data.writeInt(0);
        }
        data.writeByteArray(sample, 0, last);
        session.transact(IsolatedVideo.DECODE, data, reply, 0);
        int result = reply.readInt();
        if (result == IsolatedVideo.FAILED) {
          return new FfmpegDecoderException("Isolated video decoder: " + reply.readString());
        }
        outputBuffer.init(inputBuffer.timeUs, outputMode, /* supplementalData= */ null);
        if (result == IsolatedVideo.NO_PICTURE) {
          outputBuffer.shouldBeSkipped = true;
          return null;
        }
        // The picture's own time, once FFmpeg reordered it.
        outputBuffer.timeUs = reply.readLong();
        outputBuffer.width = reply.readInt();
        outputBuffer.height = reply.readInt();
        outputBuffer.yStride = reply.readInt();
        outputBuffer.uvStride = reply.readInt();
        outputBuffer.colorspace = reply.readInt();
        outputBuffer.decoderPrivate = reply.readLong();
        outputBuffer.format = inputBuffer.format;
        ByteBuffer picture = slots[slot];
        picture.clear();
        outputBuffer.data = picture;
        outputBuffer.shouldBeSkipped = !isAtLeastOutputStartTimeUs(outputBuffer.timeUs);
        return null;
      } finally {
        data.recycle();
        reply.recycle();
      }
    } catch (RemoteException e) {
      return new FfmpegDecoderException("Isolated video decoder: process gone", e);
    } catch (ErrnoException | RuntimeException e) {
      return new FfmpegDecoderException("Isolated video decoder: " + e.getMessage(), e);
    }
  }

  private int newSlot(VideoDecoderOutputBuffer outputBuffer) throws ErrnoException {
    int slot = slotOf.size();
    if (slot >= IsolatedVideo.MAX_SLOTS) {
      throw new IllegalStateException("no slot left");
    }
    SharedMemory memory = SharedMemory.create("ffmpeg-video-" + slot, IsolatedVideo.SLOT_SIZE);
    shared[slot] = memory;
    slots[slot] = memory.mapReadWrite();
    slotOf.put(outputBuffer, slot);
    return slot;
  }

  void setOutputMode(@C.VideoOutputMode int outputMode) {
    this.outputMode = outputMode;
  }

  /** Copies the picture its slot holds into the window, as the in-app decoder did. */
  void renderToSurface(VideoDecoderOutputBuffer outputBuffer, Surface surface) throws FfmpegDecoderException {
    if (drawer == null) {
      // Opened without the film's set-up data and never given a sample: it only holds the window.
      drawer = new FfmpegVideoDecoder(1, 1, 1, 1, new Format.Builder().setSampleMimeType(mimeType).build());
    }
    drawer.renderToSurface(outputBuffer, surface);
  }

  @Override
  public void release() {
    super.release();
    Parcel data = Parcel.obtain();
    try {
      session.transact(IsolatedVideo.CLOSE, data, null, IBinder.FLAG_ONEWAY);
    } catch (RemoteException ignored) {
      // The process is gone, and the decoder with it.
    } finally {
      data.recycle();
      binding.release();
    }
    if (drawer != null) {
      drawer.release();
      drawer = null;
    }
    for (int i = 0; i < IsolatedVideo.MAX_SLOTS; i++) {
      if (slots[i] != null) {
        SharedMemory.unmap(slots[i]);
        slots[i] = null;
      }
      if (shared[i] != null) {
        shared[i].close();
        shared[i] = null;
      }
    }
  }
}
