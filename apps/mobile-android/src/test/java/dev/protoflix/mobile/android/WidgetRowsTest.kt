package dev.protoflix.mobile.android

import dev.protoflix.core.api.Account
import dev.protoflix.core.api.Art
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.ResumeEntry
import dev.protoflix.mobile.ui.Openings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class WidgetRowsTest {
    private val line = { s: Int, e: Int, t: String -> "S$s E$e $t" }

    private fun film(id: String, private: Boolean = false, pos: Long = 0, dur: Long = 0, art: List<Art> = emptyList()) =
        ResumeEntry(Item(id, "movie", title = "Film $id", year = 2001, artwork = art), position_ms = pos, duration_ms = dur, private = private)

    @Test
    fun onlyAnAdultOrAnAdminWithoutQuickCodeSeesTheirTitles() {
        assertTrue(WidgetRows.allowed(Account("a", role = "adult")))
        assertTrue(WidgetRows.allowed(Account("a", role = "admin")))
        assertFalse(WidgetRows.allowed(Account("a", role = "child")))
        assertFalse(WidgetRows.allowed(Account("a", role = "teen")))
        assertFalse(WidgetRows.allowed(Account("a", role = "adult", has_quick_code = true)))
        assertFalse(WidgetRows.allowed(null))
    }

    @Test
    fun thePrivateSpaceNeverShowsAndThreeRowsAtMost() {
        val rows = WidgetRows.rows(listOf(film("a"), film("p", private = true), film("b"), film("c"), film("d")), line)
        assertEquals(listOf("Film a", "Film b", "Film c"), rows.map { it.title })
    }

    @Test
    fun anEpisodeShowsItsSeriesAndOpensUnderIt() {
        val e = ResumeEntry(
            Item("ep1", "episode", title = "Pilot", index_number = 1),
            parent_id = "ser1", parent_title = "The Show", season_number = 2,
        )
        val r = WidgetRows.rows(listOf(e), line).single()
        assertEquals("The Show", r.title)
        assertEquals("S2 E1 Pilot", r.line)
        assertEquals(Openings.play("ep1", "ser1"), r.opening)
    }

    @Test
    fun progressIsInThousandthsAndUnknownWithoutALength() {
        val rows = WidgetRows.rows(listOf(film("a", pos = 30_000, dur = 120_000), film("b", pos = 5)), line)
        assertEquals(250, rows[0].progress)
        assertEquals(-1, rows[1].progress)
        assertEquals("2001", rows[0].line)
    }

    @Test
    fun aPictureIsTheServersOwnOrNone() {
        val own = film("a", art = listOf(Art("backdrop", "/api/v1/images/x.jpg")))
        val other = film("b", art = listOf(Art("poster", "https://elsewhere.example/p.jpg")))
        val rows = WidgetRows.rows(listOf(own, other), line)
        assertEquals("/api/v1/images/x.jpg", rows[0].image)
        assertNull(rows[1].image)
    }

    @Test
    fun anIdThatCannotBeOpenedSafelyIsLeftOut() {
        assertEquals(listOf("Film b"), WidgetRows.rows(listOf(film("../x"), film("b")), line).map { it.title })
    }
}
