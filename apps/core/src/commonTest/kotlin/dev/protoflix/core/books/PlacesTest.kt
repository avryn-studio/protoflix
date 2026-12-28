package dev.protoflix.core.books

import dev.protoflix.core.api.BookMark
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.Unreachable
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PlacesTest {
    private val key = BookKey("http://srv", "acc_1", "bok_1")
    private val server = BooksServer()

    /** A device: what it saved survives [again]. */
    private class Device {
        var saved: String? = null
        var time = 0L
        var places = Places({ saved }, { saved = it }, { ++time })
        fun again() { places = Places({ saved }, { saved = it }, { ++time }) }
    }

    private val phone = Device()
    private val tv = Device()

    @Test
    fun a_book_begun_here_goes_on_there() = runTest {
        assertNull(phone.places.open(key, server.place))
        phone.places.read(key, at(3, 40))
        phone.places.send(server.api, key)
        assertEquals("/api/v1/books/bok_1/progress?known=none", server.sent[0].url.substringAfter("srv"))
        val there = tv.places.open(key, server.place)!!
        assertEquals(3 to 40, there.place to there.offset)
        tv.places.read(key, at(4))
        tv.places.send(server.api, key)
        assertEquals(4, server.place!!.place)
        assertNull(tv.places.find(key)!!.elsewhere)
    }

    @Test
    fun the_device_left_behind_asks_and_moves_nobody_back() = runTest {
        phone.places.open(key, server.move(at(1)))
        tv.places.open(key, server.place)
        tv.places.read(key, at(6)); tv.places.send(server.api, key)
        phone.places.read(key, at(2)); phone.places.send(server.api, key)
        assertEquals(6, server.place!!.place)
        assertEquals(6, phone.places.find(key)!!.elsewhere!!.place)
        // Reading on without an answer sends nothing.
        phone.places.read(key, at(3))
        val before = server.sent.size
        phone.places.send(server.api, key)
        assertEquals(before, server.sent.size)
        // Asked again after the app was closed.
        phone.again()
        assertEquals(6, phone.places.find(key)!!.elsewhere!!.place)
        phone.places.stay(key)
        phone.places.send(server.api, key)
        assertEquals(3, server.place!!.place)
    }

    @Test
    fun going_there_sends_nothing_and_goes_on_from_there() = runTest {
        phone.places.open(key, server.move(at(1)))
        server.move(at(6, 7))
        phone.places.read(key, at(2)); phone.places.send(server.api, key)
        assertEquals(6 to 7, phone.places.goThere(key)!!.let { it.place to it.offset })
        phone.places.read(key, at(5)); phone.places.send(server.api, key) // back one page, knowingly
        assertEquals(5, server.place!!.place)
    }

    @Test
    fun what_was_read_without_a_network_waits_and_is_not_lost() = runTest {
        phone.places.open(key, server.move(at(1)))
        server.down = true
        phone.places.read(key, at(4))
        assertTrue(runCatching { phone.places.send(server.api, key) }.exceptionOrNull() is Unreachable)
        phone.again()
        assertEquals(4, phone.places.open(key, null, online = false)!!.place)
        assertTrue(phone.places.waits("http://srv", "acc_1"))
        server.down = false
        phone.places.sync(server.api, "acc_1")
        assertEquals(4, server.place!!.place)
        assertFalse(phone.places.waits("http://srv", "acc_1"))
    }

    @Test
    fun opened_again_after_reading_offline_it_stays_here_and_offers_the_furthest() = runTest {
        phone.places.open(key, server.move(at(1)))
        phone.places.read(key, at(4))
        server.move(at(7))
        assertEquals(4, phone.places.open(key, server.place)!!.place)
        assertEquals(7, phone.places.find(key)!!.elsewhere!!.place)
        // Behind: this one is the furthest, nothing to ask.
        tv.places.open(key, server.move(at(1)))
        tv.places.read(key, at(9))
        server.move(at(8))
        assertEquals(9, tv.places.open(key, server.place)!!.place)
        assertNull(tv.places.find(key)!!.elsewhere)
        tv.places.send(server.api, key)
        assertEquals(9, server.place!!.place)
    }

    @Test
    fun a_page_turned_while_the_last_one_is_sent_is_sent_too() = runTest {
        phone.places.open(key, null)
        phone.places.read(key, at(1))
        server.meanwhile = { server.meanwhile = {}; phone.places.read(key, at(2)) }
        phone.places.send(server.api, key)
        assertEquals(2, server.place!!.place)
        assertNull(phone.places.find(key)!!.elsewhere)
    }

    @Test
    fun a_reader_coming_back_hears_of_the_other_place() {
        phone.places.open(key, server.move(at(1)))
        phone.places.heard(key, server.place)
        assertNull(phone.places.find(key)!!.elsewhere)
        phone.places.heard(key, server.move(at(5)))
        assertEquals(5, phone.places.find(key)!!.elsewhere!!.place)
    }

    @Test
    fun a_finished_book_is_further_than_any_page_and_editions_compare_by_their_share() {
        assertTrue(at(0, finished = true).beyond(at(9)))
        assertTrue(at(2).copy(file_id = "fil_2", percent = 0.5).beyond(at(4)))
        assertFalse(at(2).beyond(at(2)))
    }

    @Test
    fun a_place_the_server_will_never_take_is_not_said_for_ever() = runTest {
        val gone = BooksServer()
        val other = BookKey("http://srv", "acc_1", "bok_2")
        phone.places.read(other, at(1))
        val api = dev.protoflix.core.api.Api("http://srv", { "t" }, { "d" }, { r -> gone.open(dev.protoflix.core.api.HttpRequest("GET", r.url)) }, "test")
        phone.places.send(api, other)
        assertFalse(phone.places.waits("http://srv", "acc_1"))
    }

    @Test
    fun marks_made_without_a_network_get_their_name_later() = runTest {
        val p = phone.places
        val mark = p.add(key, BookMark("", "fil_1", 2, 5, 0.2, "ici"))
        val note = p.add(key, BookNote("", "fil_1", 2, 5, 9, 0.2, "yellow", "mots"))
        val dropped = p.add(key, BookMark("", "fil_1", 3, 0, 0.3, "non"))
        assertEquals(3, setOf(mark.id, note.id, dropped.id).size)
        p.removeMark(key, dropped.id) // never told: nothing to say
        p.edit(key, note.copy(note = "à revoir"))
        assertEquals(listOf("ici"), p.marked(key).bookmarks.map { it.label })
        phone.again()
        server.routes["POST /api/v1/books/bok_1/bookmarks"] = 201 to """{"id":"bmk_1","place":2,"offset":5,"percent":0.2,"label":"ici"}"""
        server.routes["POST /api/v1/books/bok_1/notes"] = 201 to """{"id":"not_1","place":2,"offset":5,"length":9,"color":"yellow","quote":"mots"}"""
        server.routes["PATCH /api/v1/books/bok_1/notes/not_1"] = 200 to """{"id":"not_1","note":"à revoir"}"""
        server.routes["GET /api/v1/books/bok_1/bookmarks"] = 200 to """{"items":[{"id":"bmk_1","label":"ici"},{"id":"bmk_9","label":"du site"}]}"""
        server.routes["GET /api/v1/books/bok_1/notes"] = 200 to """{"items":[{"id":"not_1","note":"à revoir"}]}"""
        phone.places.sync(server.api, "acc_1")
        assertEquals(listOf("POST", "POST", "PATCH", "GET", "GET"), server.sent.map { it.method })
        assertEquals("à revoir", server.field(2, "note"))
        assertEquals(listOf("bmk_1", "bmk_9"), phone.places.marked(key).bookmarks.map { it.id })
        assertFalse(phone.places.waits("http://srv", "acc_1"))
    }

    /** Seen on a phone (2026-12-26): the note's panel was open while its highlight went to the server; the words were lost. */
    @Test
    fun a_note_written_while_its_highlight_is_sent_is_not_lost() = runTest {
        val note = phone.places.add(key, BookNote("", "fil_1", 2, 5, 9, 0.2, "yellow", "mots"))
        server.routes["POST /api/v1/books/bok_1/notes"] = 201 to """{"id":"not_1","quote":"mots"}"""
        server.routes["PATCH /api/v1/books/bok_1/notes/not_1"] = 200 to """{"id":"not_1","note":"Belle image"}"""
        server.routes["GET /api/v1/books/bok_1/bookmarks"] = 200 to """{"items":[]}"""
        server.routes["GET /api/v1/books/bok_1/notes"] = 200 to """{"items":[{"id":"not_1","quote":"mots"}]}"""
        phone.places.syncMarks(server.api, key)
        phone.places.edit(key, note.copy(note = "Belle image"))
        assertEquals("Belle image", phone.places.marked(key).notes.single().note)
        phone.places.syncMarks(server.api, key)
        assertEquals(1, server.sent.count { it.method == "PATCH" && it.url.endsWith("/notes/not_1") })
        phone.places.removeNote(key, note.id)
        assertTrue(phone.places.marked(key).notes.isEmpty())
        phone.places.syncMarks(server.api, key)
        assertTrue(server.sent.any { it.method == "DELETE" && it.url.endsWith("/notes/not_1") })
    }

    @Test
    fun a_mark_taken_off_goes_from_the_server_even_already_gone() = runTest {
        server.routes["GET /api/v1/books/bok_1/bookmarks"] = 200 to """{"items":[{"id":"bmk_1"}]}"""
        server.routes["GET /api/v1/books/bok_1/notes"] = 200 to """{"items":[]}"""
        phone.places.syncMarks(server.api, key)
        phone.places.removeMark(key, "bmk_1")
        phone.places.syncMarks(server.api, key)
        assertTrue(server.sent.any { it.method == "DELETE" && it.url.endsWith("/bookmarks/bmk_1") })
        assertTrue(phone.places.marked(key).waiting.isEmpty())
    }

    @Test
    fun reading_time_adds_up_until_it_is_said() = runTest {
        phone.places.spent(key, "2026-12-25", 60)
        phone.places.spent(key, "2026-12-25", 30)
        server.routes["POST /api/v1/books/bok_1/time"] = 204 to ""
        phone.places.sync(server.api, "acc_1")
        assertEquals("90", server.field(0, "seconds"))
        assertFalse(phone.places.waits("http://srv", "acc_1"))
    }

    @Test
    fun another_account_or_server_is_told_nothing() = runTest {
        phone.places.read(key.copy(account = "acc_2"), at(1))
        phone.places.read(key.copy(server = "http://other"), at(1))
        phone.places.sync(server.api, "acc_1")
        assertTrue(server.sent.isEmpty())
    }
}
