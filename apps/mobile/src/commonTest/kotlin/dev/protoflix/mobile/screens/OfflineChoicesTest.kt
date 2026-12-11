package dev.protoflix.mobile.screens

import dev.protoflix.core.offline.Kept
import dev.protoflix.core.offline.KeptTitle
import dev.protoflix.mobile.Settings
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class OfflineChoicesTest {
    private class Memory : Settings {
        val values = mutableMapOf<String, String>()
        override fun get(key: String) = values[key]
        override fun set(key: String, value: String?) {
            if (value == null) values.remove(key) else values[key] = value
        }
    }

    @Test
    fun nothingChosenAsksEachTimeAndUsesMobileData() {
        val c = OfflineChoices(Memory())
        assertNull(c.quality)
        assertFalse(c.wifiOnly)
    }

    @Test
    fun aQualityChosenIsKeptAndCanBeUndone() {
        val m = Memory()
        val c = OfflineChoices(m)
        c.quality = "medium"
        assertEquals("medium", OfflineChoices(m).quality)
        c.quality = null
        assertNull(OfflineChoices(m).quality)
        assertTrue(m.values.isEmpty())
    }

    @Test
    fun anUnknownQualityIsNeitherSavedNorRead() {
        val m = Memory()
        OfflineChoices(m).quality = "4k"
        assertNull(OfflineChoices(m).quality)
        m.values[OfflineChoices.QUALITY] = "ultra"
        assertNull(OfflineChoices(m).quality)
    }

    @Test
    fun wifiOnlyIsKept() {
        val m = Memory()
        OfflineChoices(m).wifiOnly = true
        assertTrue(OfflineChoices(m).wifiOnly)
        OfflineChoices(m).wifiOnly = false
        assertFalse(OfflineChoices(m).wifiOnly)
    }

    @Test
    fun theSizeIsTheVideoRatePlusStereoSound() {
        // 45 min at 720p: (3 000 000 + 160 000) / 8 × 2 700 s.
        assertEquals(1_066_500_000L, sizeOf("medium", 45 * 60_000L))
        assertEquals(0L, sizeOf("original", 45 * 60_000L))
        assertEquals(0L, sizeOf("low", 0))
    }

    @Test
    fun theOriginalShowsItsFilesSize() {
        val film = KeptTitle("itm_1", "Film", "movie", durationMs = 7_200_000, originalBytes = 12_400_000_000)
        assertEquals(12_400_000_000L, originalSize(listOf(film)))
        // Several titles: their files added up.
        assertEquals(12_400_000_000L + 3_000_000_000L, originalSize(listOf(film, film.copy(itemId = "itm_2", originalBytes = 3_000_000_000))))
        // One unknown (an episode from a season's list): no size rather than a sum too small.
        assertEquals(0L, originalSize(listOf(film, episode(1))))
        assertEquals(0L, originalSize(emptyList()))
    }

    private fun episode(n: Int) = KeptTitle("itm_$n", "Episode $n", "episode", "series", "Series", "S1 · E$n", durationMs = 60_000)

    @Test
    fun aSeasonAsksOnceThenKeepsEveryEpisode() {
        val asked = mutableListOf<Pair<String, String>>()
        val m = Memory()
        val keep = Keep({ t, q -> asked += t.itemId to q }, { _: Kept -> }, { _: Kept -> false }, OfflineChoices(m))
        keep.chooseAll(listOf(episode(1), episode(2), episode(3)))
        assertEquals(3, keep.choosing.size)
        assertTrue(asked.isEmpty())
        keep.picked("low", always = false)
        assertEquals(listOf("itm_1" to "low", "itm_2" to "low", "itm_3" to "low"), asked)
        assertTrue(keep.choosing.isEmpty())
        assertNull(OfflineChoices(m).quality)
    }

    @Test
    fun alwaysThisQualityStopsTheQuestion() {
        val asked = mutableListOf<Pair<String, String>>()
        val m = Memory()
        val keep = Keep({ t, q -> asked += t.itemId to q }, { _: Kept -> }, { _: Kept -> false }, OfflineChoices(m))
        keep.choose(episode(1))
        keep.picked("high", always = true)
        assertEquals("high", OfflineChoices(m).quality)
        keep.choose(episode(2))
        assertTrue(keep.choosing.isEmpty())
        assertEquals(listOf("itm_1" to "high", "itm_2" to "high"), asked)
    }
}
