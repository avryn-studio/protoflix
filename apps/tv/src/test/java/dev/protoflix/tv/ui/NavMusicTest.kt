package dev.protoflix.tv.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class NavMusicTest {
    @Test
    fun `back from the player, the music page opens on what plays`() {
        val nav = Nav()
        nav.tab(Screen.Music)
        nav.current.focus.key = "recent:a"
        nav.push(Screen.Album("a"))
        nav.current.focus.key = "album:play"
        nav.push(Screen.MusicPlayer("a", 0))
        nav.back()
        assertEquals("album:play", nav.current.focus.key)
        nav.back()
        assertEquals(MUSIC_NOW, nav.current.focus.key)
    }

    @Test
    fun `from the rail, the music page opens on what plays, else where it was left`() {
        val nav = Nav()
        nav.tab(Screen.Music)
        nav.current.focus.key = "recent:a"
        nav.tab(Screen.Home)
        nav.tab(Screen.Music)
        assertEquals("recent:a", nav.current.focus.key)
        nav.tab(Screen.Home)
        nav.musicOn = { true }
        nav.tab(Screen.Music)
        assertEquals(MUSIC_NOW, nav.current.focus.key)
    }

    @Test
    fun `an album looked at while music plays is found again on the way back`() {
        val nav = Nav()
        nav.musicOn = { true }
        nav.tab(Screen.Music)
        nav.current.focus.key = "album:b"
        nav.push(Screen.Album("b"))
        nav.back()
        assertEquals("album:b", nav.current.focus.key)
    }
}
