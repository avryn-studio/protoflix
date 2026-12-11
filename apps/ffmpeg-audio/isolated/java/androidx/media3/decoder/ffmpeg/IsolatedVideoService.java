package androidx.media3.decoder.ffmpeg;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.Build;
import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;
import android.os.SharedMemory;
import android.system.ErrnoException;
import androidx.annotation.Nullable;
import androidx.annotation.RequiresApi;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.decoder.VideoDecoderOutputBuffer;
import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.List;

/**
 * Where FFmpeg decodes a film's pictures: {@code android:isolatedProcess} (see this module's manifest), so the process
 * has no network, none of the app's files and not its token (idea 5 of docs/mobile/idees.md). ProtoFlix's
 * {@link FfmpegVideoDecoder} runs here unchanged, called directly rather than through its own thread, and writes each
 * picture into the slot of shared memory the app names ({@link IsolatedVideo}).
 */
@UnstableApi
public final class IsolatedVideoService extends Service {

  /** Bound only from Android 8.1 (IsolatedFfmpegVideoRenderer): the slots are SharedMemory, API 27. */
  @Override
  @Nullable
  public IBinder onBind(Intent intent) {
    return Build.VERSION.SDK_INT >= 27 ? new Opener() : null;
  }

  /** Opens one decoder per call, each with its own binder. */
  @RequiresApi(27)
  private static final class Opener extends Binder {
    @Override
    protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
      if (code != IsolatedVideo.OPEN) {
        return super.onTransact(code, data, reply, flags);
      }
      data.enforceInterface(IsolatedVideo.DESCRIPTOR);
      String mime = data.readString();
      int threads = data.readInt();
      int inputSize = data.readInt();
      int count = data.readInt();
      List<byte[]> initializationData = new ArrayList<>();
      for (int i = 0; i < count; i++) {
        initializationData.add(data.createByteArray());
      }
      Format format = new Format.Builder().setSampleMimeType(mime).setInitializationData(initializationData).build();
      try {
        FfmpegVideoDecoder decoder = new FfmpegVideoDecoder(1, 1, inputSize, threads, format);
        reply.writeInt(1);
        reply.writeStrongBinder(new Session(decoder));
        reply.writeString(decoder.getName());
      } catch (FfmpegDecoderException | RuntimeException e) {
        reply.writeInt(0);
        reply.writeString(String.valueOf(e.getMessage()));
      }
      return true;
    }
  }

  /** One open decoder and the app's slots it writes into. Calls come one at a time from the app's decoding thread. */
  @RequiresApi(27)
  private static final class Session extends Binder {
    private final FfmpegVideoDecoder decoder;
    private final DecoderInputBuffer input;
    private final VideoDecoderOutputBuffer output = new VideoDecoderOutputBuffer(buffer -> {});
    private final ByteArrayOutputStream parts = new ByteArrayOutputStream();
    private final SharedMemory[] shared = new SharedMemory[IsolatedVideo.MAX_SLOTS];
    private final ByteBuffer[] slots = new ByteBuffer[IsolatedVideo.MAX_SLOTS];
    private boolean closed;

    Session(FfmpegVideoDecoder decoder) {
      this.decoder = decoder;
      this.input = decoder.createInputBuffer();
    }

    @Override
    protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
      switch (code) {
        case IsolatedVideo.PART:
          synchronized (this) {
            byte[] part = data.createByteArray();
            if (closed || part == null || parts.size() + part.length > IsolatedVideo.MAX_SAMPLE) {
              parts.reset();
              reply.writeInt(IsolatedVideo.FAILED);
            } else {
              parts.write(part, 0, part.length);
              reply.writeInt(IsolatedVideo.NO_PICTURE);
            }
          }
          return true;
        case IsolatedVideo.DECODE:
          synchronized (this) {
            decode(data, reply);
          }
          return true;
        case IsolatedVideo.CLOSE:
          synchronized (this) {
            close();
          }
          return true;
        default:
          return super.onTransact(code, data, reply, flags);
      }
    }

    private void decode(Parcel data, Parcel reply) {
      boolean reset = data.readInt() != 0;
      long timeUs = data.readLong();
      int outputMode = data.readInt();
      int slot = data.readInt();
      SharedMemory given = data.readInt() != 0 ? SharedMemory.CREATOR.createFromParcel(data) : null;
      byte[] last = data.createByteArray();
      String refused = closed ? "closed" : take(slot, given);
      if (refused != null || last == null) {
        if (refused != null && given != null && slot >= 0 && slot < IsolatedVideo.MAX_SLOTS && shared[slot] != given) {
          given.close();
        }
        parts.reset();
        reply.writeInt(IsolatedVideo.FAILED);
        reply.writeString(refused != null ? refused : "no sample");
        return;
      }
      input.clear();
      input.ensureSpaceForWrite(parts.size() + last.length);
      if (parts.size() > 0) {
        input.data.put(parts.toByteArray());
        parts.reset();
      }
      input.data.put(last);
      input.flip();
      input.timeUs = timeUs;
      ByteBuffer target = slots[slot];
      target.clear();
      output.data = target;
      output.shouldBeSkipped = false;
      decoder.setOutputMode(outputMode);
      FfmpegDecoderException error;
      try {
        error = decoder.decode(input, output, reset);
      } catch (RuntimeException e) {
        error = new FfmpegDecoderException("Unexpected decode error", e);
      }
      if (error != null) {
        reply.writeInt(IsolatedVideo.FAILED);
        reply.writeString(String.valueOf(error.getMessage()));
        return;
      }
      if (output.shouldBeSkipped) {
        reply.writeInt(IsolatedVideo.NO_PICTURE);
        return;
      }
      if (output.data != target) {
        // Larger than a slot: initForYuvFrame made a buffer of its own here, which the app cannot see.
        output.data = null;
        reply.writeInt(IsolatedVideo.FAILED);
        reply.writeString("picture larger than its slot");
        return;
      }
      reply.writeInt(IsolatedVideo.PICTURE);
      reply.writeLong(output.timeUs);
      reply.writeInt(output.width);
      reply.writeInt(output.height);
      reply.writeInt(output.yStride);
      reply.writeInt(output.uvStride);
      reply.writeInt(output.colorspace);
      reply.writeLong(output.decoderPrivate);
    }

    /** The slot named, mapped from what the app gave now or before. Null, or why it cannot serve. */
    @Nullable
    private String take(int slot, @Nullable SharedMemory given) {
      if (slot < 0 || slot >= IsolatedVideo.MAX_SLOTS) {
        return "no such slot";
      }
      if (given != null) {
        unmap(slot);
        if (given.getSize() > IsolatedVideo.SLOT_SIZE) {
          return "slot too large";
        }
        try {
          slots[slot] = given.mapReadWrite();
          shared[slot] = given;
        } catch (ErrnoException | RuntimeException e) {
          return "slot not mapped: " + e.getMessage();
        }
      }
      return slots[slot] == null ? "slot never given" : null;
    }

    private void unmap(int slot) {
      if (slots[slot] != null) {
        SharedMemory.unmap(slots[slot]);
        slots[slot] = null;
      }
      if (shared[slot] != null) {
        shared[slot].close();
        shared[slot] = null;
      }
    }

    private void close() {
      if (closed) {
        return;
      }
      closed = true;
      output.data = null;
      decoder.release();
      for (int i = 0; i < IsolatedVideo.MAX_SLOTS; i++) {
        unmap(i);
      }
    }
  }
}
