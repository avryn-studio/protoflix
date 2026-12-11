package androidx.media3.decoder.ffmpeg;

import androidx.media3.common.util.UnstableApi;
import android.app.Service;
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
 * The app's binding to one of FFmpeg's isolated processes (the sound's, the pictures'): made when a decoder opens,
 * dropped a minute after the last closes, so the next film in the same sitting does not wait for the process again.
 * If the process dies (a decoder crashed on a crafted file, or Android needed the memory), Android starts it again
 * while bound; the decoders open in it fail, and the server converts.
 */
@UnstableApi
final class IsolatedBinding {
  /** Starting a process on the slowest TV takes well under a second; past this, the stream goes to the server. */
  private static final long BIND_TIMEOUT_MS = 5_000;
  private static final long UNBIND_AFTER_MS = 60_000;

  private final Context context;
  private final Class<? extends Service> serviceClass;
  private final String label;
  private final Handler main = new Handler(Looper.getMainLooper());
  @Nullable private IBinder service;
  private boolean bound;
  private int open;

  private final ServiceConnection connection =
      new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder binder) {
          synchronized (IsolatedBinding.this) {
            service = binder;
            IsolatedBinding.this.notifyAll();
          }
        }

        @Override
        public void onServiceDisconnected(ComponentName name) {
          synchronized (IsolatedBinding.this) {
            service = null;
          }
        }

        @Override
        public void onBindingDied(ComponentName name) {
          synchronized (IsolatedBinding.this) {
            dropBinding();
          }
        }
      };

  private final Runnable unbind =
      () -> {
        synchronized (IsolatedBinding.this) {
          if (open == 0) {
            dropBinding();
          }
        }
      };

  IsolatedBinding(Context context, Class<? extends Service> serviceClass, String label) {
    this.context = context;
    this.serviceClass = serviceClass;
    this.label = label;
  }

  /** The service's binder, started if need be; each call is matched by {@link #release()}. */
  synchronized IBinder acquire() throws FfmpegDecoderException {
    main.removeCallbacks(unbind);
    if (!bound) {
      bound = context.bindService(new Intent(context, serviceClass), connection, Context.BIND_AUTO_CREATE);
      if (!bound) {
        throw new FfmpegDecoderException(label + ": service not found");
      }
    }
    long end = SystemClock.elapsedRealtime() + BIND_TIMEOUT_MS;
    while (service == null) {
      long left = end - SystemClock.elapsedRealtime();
      if (left <= 0) {
        throw new FfmpegDecoderException(label + ": process did not start");
      }
      try {
        wait(left);
      } catch (InterruptedException e) {
        Thread.currentThread().interrupt();
        throw new FfmpegDecoderException(label + ": interrupted", e);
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
