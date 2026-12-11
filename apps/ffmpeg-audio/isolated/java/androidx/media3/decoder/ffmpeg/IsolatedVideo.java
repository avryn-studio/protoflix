package androidx.media3.decoder.ffmpeg;

import androidx.media3.common.util.UnstableApi;
import android.annotation.SuppressLint;
import android.content.Context;
import android.os.IBinder;

/**
 * The app's side of {@link IsolatedVideoService} (idea 5 of docs/mobile/idees.md, after the sound's audit V1 zone 12):
 * FFmpeg decodes the pictures Android cannot in a process of its own, isolated by Android, and writes each one into a
 * slot of memory the app shares with it. Only compressed samples go there, and only a picture's time and size come
 * back; the app copies the finished picture to the screen, as before, without FFmpeg reading anything of the film.
 *
 * <p>The process cannot draw into the Surface itself, as the study planned: Android forbids an isolated process the
 * graphics buffers behind it (SELinux, "avc: denied { use } ... isolated_app ... hal_graphics_allocator", seen on a
 * Pixel 9 Pro, Android 16, 2026-12-11).
 *
 * <p>The binding works as the sound's ({@link IsolatedAudio}): one for the app, dropped a minute after the last decoder
 * closes.
 */
@UnstableApi
public final class IsolatedVideo {
  static final String DESCRIPTOR = "androidx.media3.decoder.ffmpeg.IsolatedVideo";
  /** On the service: opens a decoder, answers with its own binder. */
  static final int OPEN = IBinder.FIRST_CALL_TRANSACTION;
  /** On a decoder: a piece of a sample too large for one call, kept until {@link #DECODE}. */
  static final int PART = IBinder.FIRST_CALL_TRANSACTION + 1;
  /** On a decoder: the rest of a sample in; the oldest picture ready, if any, written into the slot named. */
  static final int DECODE = IBinder.FIRST_CALL_TRANSACTION + 2;
  /** On a decoder: its native context and slots freed. One way. */
  static final int CLOSE = IBinder.FIRST_CALL_TRANSACTION + 3;

  /** What {@link #PART} and {@link #DECODE} answer. */
  static final int FAILED = -1;
  static final int NO_PICTURE = 0;
  static final int PICTURE = 1;

  /**
   * The most a call carries of a sample: Binder's buffer is 1 MB for the whole process, shared by every call in flight.
   * An I picture of a high-rate film can pass 256 KB: it goes in pieces.
   */
  static final int PART_SIZE = 256 * 1024;

  /** A sample's most, in pieces: no film's comes near, and the process grows no further. */
  static final int MAX_SAMPLE = 16 * 1024 * 1024;

  /**
   * One picture slot: 1080p in 8-bit 4:2:0 with its rows rounded to 16 takes 3.1 MB, and the decoder refuses more
   * pixels (max_pixels, 1920 x 1088). Only the pages a picture touches are counted: 0.6 MB a slot for PAL.
   */
  static final int SLOT_SIZE = 4 * 1024 * 1024;

  /**
   * What a picture of this size takes in its slot: 8 bits a sample, 4:2:0, every row rounded up to 16 bytes, as
   * ffmpeg_video_jni.cc writes it (nativeGetFrame).
   */
  static long pictureSize(int width, int height) {
    long yStride = (width + 15L) & ~15L;
    long uvStride = ((width + 1L) / 2 + 15L) & ~15L;
    return yStride * height + 2 * uvStride * ((height + 1L) / 2);
  }

  /** Slots a decoder may share, at most: one per output buffer of the renderer. */
  static final int MAX_SLOTS = 8;

  /** Holds the application's context only, never an activity's. */
  @SuppressLint("StaticFieldLeak")
  private static IsolatedBinding instance;

  /** The app's one connection to the video process. */
  static synchronized IsolatedBinding get(Context context) {
    if (instance == null) {
      instance = new IsolatedBinding(context.getApplicationContext(), IsolatedVideoService.class, "Isolated video decoder");
    }
    return instance;
  }

  private IsolatedVideo() {}
}
