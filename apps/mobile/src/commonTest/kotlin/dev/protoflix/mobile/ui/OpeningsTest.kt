package dev.protoflix.mobile.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class OpeningsTest {
    @Test
    fun aFilmComesBackAsItsPlayer() {
        val o = Openings.play("m1a2", null)!!
        assertEquals(Route.Player("m1a2", null, fromStart = false), Openings.player(o))
    }

    @Test
    fun anEpisodeKeepsItsSeries() {
        val o = Openings.play("ep-7", "series_3")!!
        assertEquals(Route.Player("ep-7", "series_3", fromStart = false), Openings.player(o))
    }

    /** « Le titre que vous attendiez est arrivé », touched. */
    @Test
    fun aTitleThatArrivedOpensItsPage() {
        assertEquals(Route.Title("itm_1a"), Openings.titleOf(Openings.title("itm_1a")!!))
        assertNull(Openings.title("../admin"))
        assertNull(Openings.titleOf("title/a/b"))
        assertNull(Openings.titleOf("play/a"))
        assertNull(Openings.titleOf("title/"))
        assertNull(Openings.titleOf("server"))
    }

    @Test
    fun otherOpeningsAreNoPlayer() {
        assertNull(Openings.player("downloads"))
        assertNull(Openings.player(Openings.MUSIC))
        assertNull(Openings.player("play/"))
    }

    @Test
    fun anIdThatCouldClimbOrSplitIsRefused() {
        assertNull(Openings.play("../admin", null))
        assertNull(Openings.play("a/b", null))
        assertNull(Openings.play("a", "b c"))
        assertNull(Openings.player("play/a/b/c"))
        assertNull(Openings.player("play/a?x=1"))
    }
}
