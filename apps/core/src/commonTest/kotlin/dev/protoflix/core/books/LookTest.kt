package dev.protoflix.core.books

import dev.protoflix.core.api.BookToc
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class LookTest {
    @Test
    fun a_look_is_kept_and_nonsense_gives_the_usual_one() {
        val l = Look(paper = Paper.sepia, size = 140, scroll = true)
        assertEquals(l, Look.read(l.write()))
        assertEquals(Look(), Look.read("not json"))
        assertEquals(Look(size = 120), Look.read(null, Look(size = 120)))
        assertEquals(220, Look.read("""{"size":9999}""").size)
        assertEquals(220, Look(size = 215).bigger().size)
    }

    @Test
    fun a_television_shows_bigger_letters_in_one_column_unless_asked() {
        val tv = frameSettings(Look(), 960, Screen.Tv, "", true)
        val phone = frameSettings(Look(), 412, Screen.Phone, "", true)
        assertTrue(tv.size > phone.size)
        assertEquals(1, tv.columns)
        assertEquals(2, frameSettings(Look(spread = true), 960, Screen.Tv, "", true).columns)
        assertEquals(1, frameSettings(Look(spread = true), 412, Screen.Phone, "", true).columns)
        assertEquals("#121214", tv.paper)
        // About 68 letters to a line.
        assertEquals(((960 - 23.0 * 34) / 2).toInt(), tv.side)
    }

    @Test
    fun a_share_of_the_book_and_a_place_say_the_same() {
        val lengths = listOf(1000, 3000, 0, 6000)
        assertEquals(0.25, percentAt(lengths, 1, 1500), 0.001)
        for (p in listOf(0.0, 0.05, 0.33, 0.7)) placeAt(lengths, p).let { assertEquals(p, percentAt(lengths, it.place, it.offset), 0.001) }
        assertEquals(3, placeAt(lengths, 1.0).place)
        // A book of pictures: each page the same.
        assertEquals(0.5, percentAt(listOf(0, 0, 0, 0), 2, 0), 0.001)
    }

    @Test
    fun a_pdf_page_comes_back_from_its_share() {
        for (pages in listOf(1, 2, 7, 640)) for (p in 0 until pages) if (pages > 1) assertEquals(p, pageAt(pagePercent(p, pages), pages))
        assertEquals(1.0, pagePercent(6, 7))
    }

    @Test
    fun the_entry_one_is_under() {
        val lines = flatten(listOf(BookToc("I", 0, 0, listOf(BookToc("I.1", 0, 40))), BookToc("?", -1), BookToc("II", 2)))
        assertEquals(listOf(0, 1, 0, 0), lines.map { it.depth })
        assertEquals(0, entryAt(lines, 0, 39))
        assertEquals(1, entryAt(lines, 1, 0))
        assertEquals(3, entryAt(lines, 2, 5))
        assertEquals(listOf(0, 1, 99, 100), listOf(0.0, 0.0001, 0.9999, 1.0).map(::percentShown))
    }

    @Test
    fun the_pace_is_learnt_from_pages_turned_one_after_the_other() {
        val a = Shown(0, 0, 1000, page = 0, pages = 3)
        assertEquals(1278, learnPace(1150, a, Shown(0, 1000, 2000, page = 1, pages = 3), 30_000), "2000 a minute, a little")
        assertEquals(1000, learnPace(1000, a, Shown(0, 1000, 2000, page = 1, pages = 3), 1000))
        assertEquals(1000, learnPace(1000, a, Shown(0, 5000, 6000, page = 4), 30_000))
        assertEquals(2 to 5, minutesLeft(listOf(2000, 3000, 2000), Shown(1, 1000, 1500), 1000).let { it.first to it.second + 1 })
        assertEquals(USUAL_PACE, paceOf("nonsense"))
    }

    @Test
    fun time_is_said_by_the_minute_and_a_page_left_open_is_not_read_for_ever() {
        var now = 1_766_700_000_000L
        val said = mutableListOf<Pair<String, Int>>()
        val t = ReadingTime({ now }, { 3_600_000 }) { d, s -> said += d to s }
        t.sign(); now += 40_000; t.sign(); now += 30_000; t.sign()
        assertEquals(listOf("2025-12-25" to 70), said)
        now += 3 * 3_600_000; t.leave()
        assertEquals(300, said.last().second)
        now += 60_000; t.leave()
        assertEquals(2, said.size)
    }

    @Test
    fun a_tall_page_is_gone_down_before_it_is_turned() {
        assertEquals(860f, alongPage(0f, 2500f, 1000f, 1))
        assertEquals(1500f, alongPage(860f, 2500f, 1000f, 1), "its foot, and not past it")
        assertEquals(null, alongPage(1500f, 2500f, 1000f, 1))
        assertEquals(640f, alongPage(1500f, 2500f, 1000f, -1))
        assertEquals(null, alongPage(0f, 2500f, 1000f, -1))
        assertEquals(null, alongPage(0f, 900f, 1000f, 1), "a page that fits is turned")
    }
}
