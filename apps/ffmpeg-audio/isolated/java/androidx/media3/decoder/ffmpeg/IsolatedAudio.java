package androidx.media3.decoder.ffmpeg;

import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.ServiceConnection;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.SystemClock;
import androidx.annotation.Nullable;

/**
 * The app's side of {@link IsolatedAudioService} (audit V1, zone 12): FFmpeg reads the film's sound in a process of its
 * own, isolated by Android (no network, none of the app's files, not its token), and hands back PCM. A decoder flaw
 * that a crafted file sets off stays in that process; if it dies, the sound fails and the server converts it.
 *
 * <p>One binding for the app, made when a decoder opens and dropped a minute after the last closes: the next film in
 * the same sitting does not wait for the process again.
 */
public final class IsolatedAudio {
  static final String DESCRIPTOR = "androidx.media3.decoder.ffmpeg.IsolatedAudio";
  /** On the service: opens a decoder, answers with its own binder. */
  static final int OPEN = IBinder.FIRST_CALL_TRANSACTION;
  /** On a decoder: one compressed sample in, its PCM out. */
  static final int DECODE = IBinder.FIRST_CALL_TRANSACTION + 1;
  /** On a decoder: its native context freed. */
  static final int CLOSE = IBinder.FIRST_CALL_TRANSACTION + 2;

  /** Starting a process on the slowest TV takes well under a second; past this, the sound goes to the server. */
  private static final long BIND_TIMEOUT_MS = 5_000;
  private static final long UNBIND_AFTER_MS = 60_000;

  @Nullable private static IsolatedAudio instance;

  /** The app's one connection. */
  public static synchronized IsolatedAudio get(Context context) {
    if (instance == null) {
      instance = new IsolatedAudio(context.getApplicationContext());
    }
    return instance;
  }

  private final Context context;
  private final Handler main = new Handler(Looper.getMainLooper());
  @Nullable private IBinder service;
  private boolean bound;
  private int open;

  private final ServiceConnection connection =
      new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder binder) {
          synchronized (IsolatedAudio.this) {
            service = binder;
            IsolatedAudio.this.notifyAll();
          }
        }

        @Override
        public void onServiceDisconnected(ComponentName name) {
          // The process died (a decoder crashed, or Android needed the memory): Android starts it again while bound.
          synchronized (IsolatedAudio.this) {
            service = null;
          }
        }

        @Override
        public void onBindingDied(ComponentName name) {
          synchronized (IsolatedAudio.this) {
            dropBinding();
          }
        }
      };

  private final Runnable unbind =
      () -> {
        synchronized (IsolatedAudio.this) {
          if (open == 0) {
            dropBinding();
          }
        }
      };

  private IsolatedAudio(Context context) {
    this.context = context;
  }

  /** The service's binder, started if need be; each call is matched by {@link #release()}. */
  synchronized IBinder acquire() throws FfmpegDecoderException {
    main.removeCallbacks(unbind);
    if (!bound) {
      bound = context.bindService(new Intent(context, IsolatedAudioService.class), connection, Context.BIND_AUTO_CREATE);
      if (!bound) {
        throw new FfmpegDecoderException("Isolated audio decoder: service not found");
      }
    }
    long end = SystemClock.elapsedRealtime() + BIND_TIMEOUT_MS;
    while (service == null) {
      long left = end - SystemClock.elapsedRealtime();
      if (left <= 0) {
        throw new FfmpegDecoderException("Isolated audio decoder: process did not start");
      }
      try {
        wait(left);
      } catch (InterruptedException e) {
        Thread.currentThread().interrupt();
        throw new FfmpegDecoderException("Isolated audio decoder: interrupted", e);
      }
    }
    open++;
    return service;
  }

  synchronized void release() {
    if (open > 0 && --open == 0) {
      main.postDelayed(unbind, UNBIND_AFTER_MS);
    }
  }

  private void dropBinding() {
    if (bound) {
      try {
        context.unbindService(connection);
      } catch (IllegalArgumentException ignored) {
        // Already unbound by Android.
      }
    }
    bound = false;
    service = null;
  }
}
