package androidx.media3.decoder.ffmpeg;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class IsolatedVideoTest {

  @Test
  public void everyPictureTheRendererTakesFitsASlot() {
    // The renderer takes up to 1920 on the long side and 1088 on the short, either way round (ExperimentalFfmpegVideoRenderer).
    for (int w = 2; w <= 1920; w += 2) {
      assertTrue("landscape " + w, IsolatedVideo.pictureSize(w, 1088) <= IsolatedVideo.SLOT_SIZE);
      assertTrue("portrait " + w, IsolatedVideo.pictureSize(1088, w) <= IsolatedVideo.SLOT_SIZE);
    }
    assertTrue(IsolatedVideo.pictureSize(1919, 1087) <= IsolatedVideo.SLOT_SIZE);
  }

  @Test
  public void aPictureTakesWhatTheNativeCodeWrites() {
    // PAL: Y 720 x 576, then two chroma planes of 368 (360 rounded to 16) x 288.
    assertEquals(720L * 576 + 2L * 368 * 288, IsolatedVideo.pictureSize(720, 576));
    // Odd sides round up, as the native code does.
    assertEquals(16L * 3 + 2L * 16 * 2, IsolatedVideo.pictureSize(3, 3));
  }

  @Test
  public void aPictureTooTallForASlotIsSeen() {
    // FFmpeg's max_pixels lets a thin, very tall stream through; its padded rows pass a slot, and the format is refused.
    assertTrue(IsolatedVideo.pictureSize(2, 1_044_480) > IsolatedVideo.SLOT_SIZE);
  }

  @Test
  public void aSampleCrossesInPiecesUnderBindersBuffer() {
    // Binder's buffer is 1 MB for the whole process: a piece stays well under, with the sound's calls beside it.
    assertTrue(IsolatedVideo.PART_SIZE <= 256 * 1024);
    assertTrue(IsolatedVideo.MAX_SAMPLE % IsolatedVideo.PART_SIZE == 0);
  }
}
