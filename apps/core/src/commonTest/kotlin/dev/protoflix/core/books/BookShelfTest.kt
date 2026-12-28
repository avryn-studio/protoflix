package dev.protoflix.core.books

import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookFile
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class BookShelfTest {
    private class Disk : BookDisk {
        val files = linkedMapOf<String, ByteArray>()
        override fun read(path: String) = files[path]
        override fun write(path: String, bytes: ByteArray) { files[path] = bytes }
        override fun begin(path: String) = object : BookWriter {
            var all = byteArrayOf()
            override fun write(bytes: ByteArray, count: Int) { all += bytes.copyOf(count) }
            override fun done() { files[path] = all }
            override fun drop() {}
        }
        override fun size(path: String) = files.filterKeys { it == path || it.startsWith("$path/") }.values.sumOf { it.size.toLong() }
        override fun delete(path: String) { files.keys.removeAll { it == path || it.startsWith("$path/") } }
        override fun list(path: String) = files.keys.filter { it.startsWith("$path/") }.map { it.substringAfterLast('/') }
        override fun touch(path: String) { files.remove(path)?.let { files[path] = it } }
        override fun local(path: String) = "/data/$path"
    }

    private val key = BookKey("http://srv", "acc_1", "bok_1")
    private val epub = BookFile("fil_1", "epub")
    private val book = Book("bok_1", "Vingt mille lieues", files = listOf(epub))
    private val server = BooksServer().apply {
        val f = "GET /api/v1/books/bok_1/files/fil_1"
        routes["$f/content"] = 200 to """{"format":"epub","pages":2,"lengths":[5,6]}"""
        routes["$f/chapters/0"] = 200 to """{"html":"un","resources":[4],"length":5}"""
        routes["$f/chapters/1"] = 200 to """{"html":"deux","resources":[4],"length":6}"""
        routes["$f/resources/4"] = 200 to "image"
    }
    private val disk = Disk()
    private var saved: String? = null
    private fun shelf() = BookShelf({ saved }, { saved = it }, disk)

    @Test
    fun a_kept_book_opens_without_a_network() = runTest {
        shelf().run {
            want(key, book, epub)
            assertNull(chapters(key, "fil_1"), "not whole yet")
            fetch(server.api, "acc_1")
        }
        server.down = true
        val s = shelf()
        assertEquals(KeptBook.KEPT, s.find(key)!!.state)
        assertEquals(listOf(5, 6), s.content(key, "fil_1")!!.lengths)
        val c = s.chapters(key, "fil_1")!!
        assertEquals("deux", c.chapter(1).html)
        assertContentEquals("image".encodeToByteArray(), c.resource(4)!!.bytes)
        assertEquals("image/png", c.resource(4)!!.type)
        s.remove(key)
        assertTrue(disk.files.isEmpty() && s.items.value.isEmpty())
    }

    @Test
    fun cut_short_it_goes_on_from_there() = runTest {
        val s = shelf()
        s.want(key, book, epub)
        val whole = server.routes.remove("GET /api/v1/books/bok_1/files/fil_1/chapters/1")!!
        runCatching { s.fetch(server.api, "acc_1") }
        assertEquals(KeptBook.FETCHING, s.find(key)!!.state)
        server.routes["GET /api/v1/books/bok_1/files/fil_1/chapters/1"] = whole
        server.sent.clear()
        s.fetch(server.api, "acc_1")
        assertEquals(KeptBook.KEPT, s.find(key)!!.state)
        assertEquals(1, server.sent.count { "/chapters/" in it.url })
    }

    @Test
    fun an_id_never_climbs_out_of_the_folder() {
        assertFailsWith<IllegalStateException> { shelf().want(key.copy(book = "../../x"), book, epub) }
        assertFailsWith<IllegalStateException> { shelf().want(key, book, epub.copy(id = "a/b")) }
    }

    @Test
    fun each_account_sees_its_own_and_a_server_left_takes_its_books() = runTest {
        val s = shelf()
        s.want(key, book, epub)
        s.want(key.copy(account = "acc_2"), book, epub)
        assertEquals(1, s.of("http://srv", "acc_1").size)
        assertEquals(1, s.others("http://srv", "acc_1").size)
        s.drop("http://srv")
        assertTrue(s.items.value.isEmpty())
    }
}
