package dev.protoflix.core.books

import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.Wire
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

@OptIn(ExperimentalCoroutinesApi::class)
class BookReadingTest {
    private val server = BooksServer()
    private val epub = BookFile("fil_1", "epub")
    private val pdf = BookFile("fil_2", "pdf")
    private fun serve(files: List<BookFile> = listOf(epub, pdf)) {
        server.routes["GET /api/v1/books/bok_1"] = 200 to Wire.encodeToString(Book.serializer(), Book("bok_1", "Titre", files = files, progress = server.place))
        server.routes["GET /api/v1/books/bok_1/files/fil_1/content"] = 200 to """{"format":"epub","lengths":[1000,1000,1000]}"""
        server.routes["GET /api/v1/books/bok_1/files/fil_2/content"] = 200 to """{"format":"pdf","pages":11}"""
        server.routes["GET /api/v1/books/bok_1/bookmarks"] = 200 to """{"items":[]}"""
        server.routes["GET /api/v1/books/bok_1/notes"] = 200 to """{"items":[]}"""
        server.routes["POST /api/v1/books/bok_1/time"] = 204 to ""
    }

    private inner class Device(scope: CoroutineScope) {
        val settings = mutableMapOf<String, String>()
        var time = 1_766_700_000_000L
        val room = BookRoom(
            Places({ null }, {}, { ++time }), BookShelf({ null }, {}, NoDisk), scope, { server.api }, { "acc_1" }, { "http://srv" }, { time }, { 0 }, { settings[it] }, { k, v -> settings[k] = v },
        )
    }

    private object NoDisk : BookDisk {
        override fun read(path: String): ByteArray? = null
        override fun write(path: String, bytes: ByteArray) = Unit
        override fun begin(path: String) = error("no disk")
        override fun size(path: String) = 0L
        override fun delete(path: String) = Unit
        override fun list(path: String) = emptyList<String>()
        override fun touch(path: String) = Unit
        override fun local(path: String) = path
    }

    private fun test(f: suspend TestScope.(() -> Device) -> Unit) = runTest {
        val scope = CoroutineScope(coroutineContext + Job(coroutineContext[Job]))
        f { Device(scope) }
        scope.cancel()
    }

    private fun page(place: Int, offset: Int, until: Int = offset + 200, end: Boolean = false, page: Int = offset / 200) = Shown(place, offset, until, percentAt(listOf(1000, 1000, 1000), place, offset), page, 5, end)

    @Test
    fun an_epub_begun_on_one_screen_goes_on_at_the_same_words_on_the_other() = test { device ->
        serve()
        val phone = BookReading.open(device().room, "bok_1")
        assertEquals(Target(0), phone.start)
        phone.shown(page(0, 0)); phone.shown(page(0, 200)); phone.shown(page(1, 400))
        advanceTimeBy(1300); runCurrent()
        assertEquals(1 to 400, server.place!!.let { it.place to it.offset })
        serve()
        // A television fits other words on a page: the place is still on it, and nothing is written over it.
        val tv = BookReading.open(device().room, "bok_1")
        assertEquals(Target(1, 400), tv.start)
        val writes = server.sent.count { it.method == "PUT" }
        tv.shown(page(1, 350, 650)); tv.shown(page(1, 380, 700))
        advanceTimeBy(1300); runCurrent()
        assertEquals(writes, server.sent.count { it.method == "PUT" })
        tv.shown(page(1, 700, 1000)); advanceTimeBy(1300); runCurrent()
        assertEquals(700, server.place!!.offset)
    }

    @Test
    fun a_pdf_goes_on_at_the_same_page_and_an_other_edition_about_as_far() = test { device ->
        serve(listOf(pdf))
        val phone = BookReading.open(device().room, "bok_1")
        phone.shownPage(0); phone.shownPage(6); phone.leave(); runCurrent()
        assertEquals(6 to 0.6, server.place!!.let { it.place to it.percent })
        serve()
        assertEquals(Target(6), BookReading.open(device().room, "bok_1").start)
        assertEquals(1, BookReading.open(device().room, "bok_1", "fil_1").start.place, "0.6 of the letters: the second chapter")
        server.move(BookProgress("fil_1", 1, 500, 0.5))
        serve()
        assertEquals(5, BookReading.open(device().room, "bok_1", "fil_2").start.place, "half of eleven pages")
    }

    @Test
    fun a_book_is_finished_by_its_last_page_read_not_jumped_to() = test { device ->
        serve()
        val r = BookReading.open(device().room, "bok_1")
        r.shown(page(0, 0)); r.shown(page(2, 800, end = true)); r.leave(); runCurrent()
        assertEquals(false, server.place!!.finished)
        r.shown(page(2, 600)); r.shown(page(2, 800, end = true)); r.leave(); runCurrent()
        assertEquals(true, server.place!!.finished)
        serve()
        assertEquals(Target(0), BookReading.open(device().room, "bok_1").start, "a finished book starts again")
    }

    @Test
    fun the_other_place_is_offered_and_gone_to() = test { device ->
        serve()
        val r = BookReading.open(device().room, "bok_1")
        r.shown(page(0, 0))
        server.move(BookProgress("fil_1", 2, 10, 0.67))
        r.shown(page(0, 200)); advanceTimeBy(1300); runCurrent()
        assertEquals(2, r.elsewhere.first()!!.place)
        assertEquals(Target(2, 10), r.goThere())
        assertNull(r.elsewhere.first())
        r.shown(page(2, 0)); advanceTimeBy(1300); runCurrent()
        assertEquals(10, server.place!!.offset, "arriving there writes nothing")
    }

    @Test
    fun a_bookmark_is_put_and_taken_off_the_page_shown() = test { device ->
        serve()
        val r = BookReading.open(device().room, "bok_1")
        r.shown(page(1, 200).copy(text = "Il était une fois"))
        assertEquals(true, r.toggleMark(emptyList()))
        val marks = r.marks.first().bookmarks
        assertEquals("Il était une fois", marks.single().label)
        assertEquals(false, r.toggleMark(marks))
        assertEquals(0, r.marks.first().bookmarks.size)
    }

    @Test
    fun a_locked_book_says_so() = test { device ->
        serve(listOf(BookFile("fil_1", "epub", "protected", "adobe")))
        assertEquals("locked", assertFailsWith<BookClosed> { BookReading.open(device().room, "bok_1") }.why)
    }
}
