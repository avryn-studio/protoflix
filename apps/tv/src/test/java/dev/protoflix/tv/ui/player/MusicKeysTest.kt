package dev.protoflix.tv.ui.player

import android.view.KeyEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class MusicKeysTest {
    @Test
    fun `the media keys ask something of the music, the others nothing`() {
        assertEquals(MusicKeys.Ask.Pause, MusicKeys.ask(KeyEvent.KEYCODE_MEDIA_PAUSE))
        assertEquals(MusicKeys.Ask.Play, MusicKeys.ask(KeyEvent.KEYCODE_MEDIA_PLAY))
        assertEquals(MusicKeys.Ask.Toggle, MusicKeys.ask(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE))
        assertEquals(MusicKeys.Ask.Next, MusicKeys.ask(KeyEvent.KEYCODE_MEDIA_NEXT))
        for (k in listOf(KeyEvent.KEYCODE_BACK, KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_VOLUME_UP)) assertEquals(null, MusicKeys.ask(k))
    }

    @Test
    fun `without music, a media key ends the screen saver like any other`() {
        assertFalse(MusicKeys.overSaver(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MEDIA_PAUSE)))
    }
}
