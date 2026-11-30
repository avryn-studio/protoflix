package androidx.media3.decoder.ffmpeg;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.decoder.SimpleDecoderOutputBuffer;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.List;

/**
 * Where FFmpeg reads a film's sound: {@code android:isolatedProcess} (see this module's manifest), so the process has
 * no network, none of the app's files and not its token (audit V1, zone 12). Media3's {@link FfmpegAudioDecoder} runs
 * here unchanged, called directly rather than through its own thread: one sample in, its PCM out.
 */
@UnstableApi
public final class IsolatedAudioService extends Service {

  @Override
  public IBinder onBind(Intent intent) {
    return new Opener();
  }

  /** Opens one decoder per call, each with its own binder. */
  private static final class Opener extends Binder {
    @Override
    protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
      if (code != IsolatedAudio.OPEN) {
        return super.onTransact(code, data, reply, flags);
      }
      data.enforceInterface(IsolatedAudio.DESCRIPTOR);
      String mime = data.readString();
      int sampleRate = data.readInt();
      int channelCount = data.readInt();
      boolean outputFloat = data.readInt() != 0;
      int inputSize = data.readInt();
      int count = data.readInt();
      List<byte[]> initializationData = new ArrayList<>();
      for (int i = 0; i < count; i++) {
        initializationData.add(data.createByteArray());
      }
      Format format =
          new Format.Builder()
              .setSampleMimeType(mime)
              .setSampleRate(sampleRate)
              .setChannelCount(channelCount)
              .setInitializationData(initializationData)
              .build();
      try {
        FfmpegAudioDecoder decoder = new FfmpegAudioDecoder(format, 1, 1, inputSize, outputFloat);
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

  /** One open decoder. */
  private static final class Session extends Binder {
    private final FfmpegAudioDecoder decoder;
    private final DecoderInputBuffer input;
    private final SimpleDecoderOutputBuffer output = new SimpleDecoderOutputBuffer(buffer -> {});
    private boolean closed;

    Session(FfmpegAudioDecoder decoder) {
      this.decoder = decoder;
      this.input = decoder.createInputBuffer();
    }

    @Override
    protected synchronized boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
      if (code == IsolatedAudio.CLOSE) {
        if (!closed) {
          closed = true;
          decoder.release();
        }
        return true;
      }
      if (code != IsolatedAudio.DECODE) {
        return super.onTransact(code, data, reply, flags);
      }
      if (closed) {
        reply.writeInt(-1);
        reply.writeString("closed");
        return true;
      }
      boolean reset = data.readInt() != 0;
      long timeUs = data.readLong();
      byte[] sample = data.createByteArray();
      input.clear();
      input.ensureSpaceForWrite(sample.length);
      input.data.put(sample);
      input.flip();
      input.timeUs = timeUs;
      output.shouldBeSkipped = false;
      FfmpegDecoderException error;
      try {
        error = decoder.decode(input, output, reset);
      } catch (RuntimeException e) {
        error = new FfmpegDecoderException("Unexpected decode error", e);
      }
      if (error != null) {
        reply.writeInt(-1);
        reply.writeString(String.valueOf(error.getMessage()));
      } else if (output.shouldBeSkipped || output.data == null) {
        reply.writeInt(0);
      } else {
        ByteBuffer pcm = output.data;
        byte[] bytes = new byte[pcm.remaining()];
        pcm.get(bytes);
        reply.writeInt(bytes.length);
        reply.writeByteArray(bytes);
        reply.writeInt(decoder.getChannelCount());
        reply.writeInt(decoder.getSampleRate());
      }
      return true;
    }
  }
}
