package androidx.media3.decoder.ffmpeg;

import androidx.media3.common.util.UnstableApi;
import android.content.Context;
import android.os.IBinder;

/**
 * The app's side of {@link IsolatedAudioService} (audit V1, zone 12): FFmpeg reads the film's sound in a process of its
 * own, isolated by Android (no network, none of the app's files, not its token), and hands back PCM. A decoder flaw
 * that a crafted file sets off stays in that process; if it dies, the sound fails and the server converts it.
 *
 * <p>One binding for the app ({@link IsolatedBinding}), made when a decoder opens and dropped a minute after the last
 * closes: the next film in the same sitting does not wait for the process again.
 */
@UnstableApi
public final class IsolatedAudio {
  static final String DESCRIPTOR = "androidx.media3.decoder.ffmpeg.IsolatedAudio";
  /** On the service: opens a decoder, answers with its own binder. */
  static final int OPEN = IBinder.FIRST_CALL_TRANSACTION;
  /** On a decoder: one compressed sample in, its PCM out. */
  static final int DECODE = IBinder.FIRST_CALL_TRANSACTION + 1;
  /** On a decoder: its native context freed. */
  static final int CLOSE = IBinder.FIRST_CALL_TRANSACTION + 2;

  private static IsolatedAudio instance;

  /** The app's one connection. */
  public static synchronized IsolatedAudio get(Context context) {
    if (instance == null) {
      instance = new IsolatedAudio(context.getApplicationContext());
    }
    return instance;
  }

  private final IsolatedBinding binding;

  private IsolatedAudio(Context context) {
    binding = new IsolatedBinding(context, IsolatedAudioService.class, "Isolated audio decoder");
  }

  /** The service's binder, started if need be; each call is matched by {@link #release()}. */
  IBinder acquire() throws FfmpegDecoderException {
    return binding.acquire();
  }

  void release() {
    binding.release();
  }
}
