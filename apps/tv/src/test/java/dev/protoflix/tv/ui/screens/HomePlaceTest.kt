package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.Item
import org.junit.Assert.assertEquals
import org.junit.Test

class HomePlaceTest {
    private fun floor(id: String, vararg titles: String) =
        Floor(id, 0, titles.map { FloorEntry(Item(id = it, kind = "movie", title = it), it) })

    @Test
    fun `the remote stays on its title when a new one arrives before it`() {
        val place = HomePlace().apply { floor = 1; index["movies"] = 1 }
        val old = listOf(floor("hero", "a"), floor("movies", "a", "b"))
        val new = listOf(floor("hero", "new", "a"), floor("movies", "new", "a", "b"))
        place.follow(old, new)
        assertEquals(2, place.index["movies"])
        assertEquals(1, place.floor)
    }

    @Test
    fun `the remote stays on its floor when another floor appears before it`() {
        val place = HomePlace().apply { floor = 1 }
        val old = listOf(floor("hero", "a"), floor("movies", "a"))
        val new = listOf(floor("hero", "a"), floor("resume", "z"), floor("movies", "a"))
        place.follow(old, new)
        assertEquals(2, place.floor)
    }

    @Test
    fun `a title that left keeps the place it had`() {
        val place = HomePlace().apply { index["movies"] = 1 }
        val old = listOf(floor("movies", "a", "b"))
        val new = listOf(floor("movies", "a", "c"))
        place.follow(old, new)
        assertEquals(1, place.index["movies"])
    }
}
