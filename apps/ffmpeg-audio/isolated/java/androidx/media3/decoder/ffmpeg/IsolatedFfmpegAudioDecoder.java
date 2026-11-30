package androidx.media3.decoder.ffmpeg;

import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;
import androidx.annotation.Nullable;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.decoder.SimpleDecoder;
import androidx.media3.decoder.SimpleDecoderOutputBuffer;
import java.nio.ByteBuffer;

/**
 * The player's side of a decoder in {@link IsolatedAudioService}: each compressed sample crosses to that process, its
 * PCM comes back. A process that died fails the sound like a decoder error would.
 */
@UnstableApi
public final class IsolatedFfmpegAudioDecoder
    extends SimpleDecoder<DecoderInputBuffer, SimpleDecoderOutputBuffer, FfmpegDecoderException> {

  private final IsolatedAudio audio;
  private final IBinder session;
  private final String name;
  private final @C.PcmEncoding int encoding;
  private volatile int channelCount;
  private volatile int sampleRate;
  private byte[] sample = new byte[0];

  IsolatedFfmpegAudioDecoder(
      IsolatedAudio audio, Format format, int numBuffers, int initialInputBufferSize, boolean outputFloat)
      throws FfmpegDecoderException {
    super(new DecoderInputBuffer[numBuffers], new SimpleDecoderOutputBuffer[numBuffers]);
    this.audio = audio;
    this.encoding = outputFloat ? C.ENCODING_PCM_FLOAT : C.ENCODING_PCM_16BIT;
    IBinder service = audio.acquire();
    Parcel data = Parcel.obtain();
    Parcel reply = Parcel.obtain();
    try {
      data.writeInterfaceToken(IsolatedAudio.DESCRIPTOR);
      data.writeString(format.sampleMimeType);
      data.writeInt(format.sampleRate);
      data.writeInt(format.channelCount);
      data.writeInt(outputFloat ? 1 : 0);
      data.writeInt(initialInputBufferSize);
      data.writeInt(format.initializationData.size());
      for (byte[] init : format.initializationData) {
        data.writeByteArray(init);
      }
      service.transact(IsolatedAudio.OPEN, data, reply, 0);
      if (reply.readInt() != 1) {
        throw new FfmpegDecoderException("Isolated audio decoder: " + reply.readString());
      }
      session = reply.readStrongBinder();
      name = "isolated-" + reply.readString();
    } catch (RemoteException e) {
      audio.release();
      throw new FfmpegDecoderException("Isolated audio decoder: process gone", e);
    } catch (FfmpegDecoderException | RuntimeException e) {
      audio.release();
      throw e;
    } finally {
      data.recycle();
      reply.recycle();
    }
    setInitialInputBufferSize(initialInputBufferSize);
  }

  @Override
  public String getName() {
    return name;
  }

  @Override
  protected DecoderInputBuffer createInputBuffer() {
    return new DecoderInputBuffer(DecoderInputBuffer.BUFFER_REPLACEMENT_MODE_NORMAL);
  }

  @Override
  protected SimpleDecoderOutputBuffer createOutputBuffer() {
    return new SimpleDecoderOutputBuffer(this::releaseOutputBuffer);
  }

  @Override
  protected FfmpegDecoderException createUnexpectedDecodeException(Throwable error) {
    return new FfmpegDecoderException("Unexpected decode error", error);
  }

  @Override
  @Nullable
  protected FfmpegDecoderException decode(
      DecoderInputBuffer inputBuffer, SimpleDecoderOutputBuffer outputBuffer, boolean reset) {
    ByteBuffer input = inputBuffer.data;
    if (input == null) {
      outputBuffer.shouldBeSkipped = true;
      return null;
    }
    int size = input.limit();
    if (sample.length != size) {
      sample = new byte[size];
    }
    input.position(0);
    input.get(sample);
    Parcel data = Parcel.obtain();
    Parcel reply = Parcel.obtain();
    try {
      data.writeInt(reset ? 1 : 0);
      data.writeLong(inputBuffer.timeUs);
      data.writeByteArray(sample);
      session.transact(IsolatedAudio.DECODE, data, reply, 0);
      int result = reply.readInt();
      if (result < 0) {
        return new FfmpegDecoderException("Error decoding: " + reply.readString());
      }
      if (result == 0) {
        outputBuffer.shouldBeSkipped = true;
        return null;
      }
      byte[] pcm = reply.createByteArray();
      channelCount = reply.readInt();
      sampleRate = reply.readInt();
      ByteBuffer output = outputBuffer.init(inputBuffer.timeUs, pcm.length);
      output.put(pcm);
      output.flip();
      return null;
    } catch (RemoteException e) {
      return new FfmpegDecoderException("Isolated audio decoder: process gone", e);
    } finally {
      data.recycle();
      reply.recycle();
    }
  }

  @Override
  public void release() {
    super.release();
    Parcel data = Parcel.obtain();
    try {
      session.transact(IsolatedAudio.CLOSE, data, null, IBinder.FLAG_ONEWAY);
    } catch (RemoteException ignored) {
      // The process is gone, and the decoder with it.
    } finally {
      data.recycle();
      audio.release();
    }
  }

  public int getChannelCount() {
    return channelCount;
  }

  public int getSampleRate() {
    return sampleRate;
  }

  public @C.PcmEncoding int getEncoding() {
    return encoding;
  }
}
