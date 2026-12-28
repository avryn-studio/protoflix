package dev.protoflix.core.books

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.book
import dev.protoflix.core.api.bookNotes
import dev.protoflix.core.api.bookSearch
import dev.protoflix.core.api.books
import dev.protoflix.core.api.clearBookProgress
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import org.junit.Assume.assumeTrue
import java.io.File
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull

/**
 * The apps' own code against a real server holding the site's test books (web/e2e/books.ts): two devices with one
 * account. Only run when PROTOFLIX_TRIAL gives `address|email|password` of a throwaway server.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveServerTest {
    private class Device(address: String, private val disk: File) {
        var token: String? = null
        var down = false
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default.limitedParallelism(1))
        val api = Api(address, { token }, { null }, OkHttpTransport(OkHttpClient()), "test", ready = { if (down) throw Unreachable(RuntimeException("cut")) })
        private val kept = mutableMapOf<String, String>()
        private var time = System.currentTimeMillis()
        val room = BookRoom(
            Places({ kept["p"] }, { kept["p"] = it }, { ++time }), BookShelf({ kept["s"] }, { kept["s"] = it }, AndroidBookDisk(disk)),
            scope, { api }, { "me" }, { address }, { ++time }, { 0 }, { kept[it] }, { k, v -> kept[k] = v },
        )
    }

    private suspend fun until(what: String, f: suspend () -> Boolean) = try {
        withTimeout(15_000) { while (!f()) delay(50) }
    } catch (e: Exception) {
        throw AssertionError("never: $what", e)
    }

    @Test
    fun begun_on_one_screen_gone_on_with_on_the_other() {
        val trial = System.getenv("PROTOFLIX_TRIAL")
        assumeTrue("no trial server", trial != null)
        val (address, email, password) = trial!!.split("|")
        Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1)) // the progress of a download is told there
        val root = Files.createTempDirectory("live-books").toFile()
        val phone = Device(address, File(root, "phone"))
        val tv = Device(address, File(root, "tv"))
        try {
            runBlocking {
                phone.token = phone.api.login(email, password, DeviceInfo("Téléphone", "protoflix-mobile")).token
                tv.token = tv.api.login(email, password, DeviceInfo("TV", "protoflix-tv")).token
                val all = phone.api.books().items.map { phone.api.book(it.id) }
                val epub = all.first { b -> b.title.startsWith("Le Phare") }
                val pdf = all.first { b -> b.readable.any { it.format == BookFile.PDF } }
                for (d in listOf(phone, tv)) for (b in listOf(epub, pdf)) d.api.clearBookProgress(b.id)

                // An EPUB: the same words on the other screen, whatever a page holds there.
                val file = epub.readable.first { it.format == BookFile.EPUB }.id
                val r = BookReading.open(phone.room, epub.id, file)
                val lengths = r.content.lengths
                fun page(place: Int, offset: Int) = Shown(place, offset, offset + 100, percentAt(lengths, place, offset), 0, 9)
                assertEquals(Target(0), r.start)
                r.shown(page(0, 0)); r.shown(page(1, 40)); r.leave()
                until("the phone's place on the server") { tv.api.book(epub.id).progress?.place == 1 }
                assertEquals(Target(1, 40), BookReading.open(tv.room, epub.id, file).start)

                // Found in the book, and a note written after its highlight was sent.
                val hit = phone.api.bookSearch(epub.id, file, "scintillement").hits.single()
                assertEquals("scintillement", hit.match)
                val made = phone.room.places.add(r.key, BookNote("", file, hit.chapter, hit.offset, hit.length, 0.9, "blue", hit.match))
                phone.room.places.syncMarks(phone.api, r.key)
                phone.room.places.edit(r.key, made.copy(note = "Belle image"))
                phone.room.places.syncMarks(phone.api, r.key)
                assertEquals("Belle image", tv.api.bookNotes(epub.id).single { it.quote == hit.match && it.color == "blue" }.note)
                phone.room.places.removeNote(r.key, made.id)
                phone.room.places.syncMarks(phone.api, r.key)
                assertEquals(0, tv.api.bookNotes(epub.id).count { it.quote == hit.match && it.color == "blue" })

                // The phone reads on without a network, the television goes further meanwhile: asked, never moved.
                r.shown(page(1, 0))
                phone.down = true
                r.shown(page(1, 60)); r.leave()
                val t = BookReading.open(tv.room, epub.id, file)
                val far = lengths.lastIndex
                t.shown(page(1, 40)); t.shown(page(far, 10)); t.leave()
                until("the television's place") { tv.api.book(epub.id).progress?.place == far }
                phone.down = false
                phone.room.sync()
                until("the question on the phone") { r.elsewhere.first() != null }
                assertEquals(far, tv.api.book(epub.id).progress?.place, "the server kept the furthest")
                assertEquals(Target(far, 10), r.goThere())

                // Kept on the phone, it opens without a network.
                phone.room.shelf.want(r.key, epub, r.file)
                phone.room.sync()
                until("the book kept") { phone.room.shelf.find(r.key)?.state == KeptBook.KEPT }
                phone.down = true
                val alone = BookReading.open(phone.room, epub.id)
                assertEquals(Target(far, 10), alone.start)
                val chapter = alone.chapters().chapter(0)
                assertEquals(phone.api.baseUrl, address)
                assertEquals(false, "<script" in chapter.html)
                for (id in chapter.resources) assertNotNull(alone.chapters().resource(id))
                phone.down = false

                // A PDF: the same page, and the whole file on the device.
                val f = pdf.readable.first { it.format == BookFile.PDF }
                val p = BookReading.open(phone.room, pdf.id, f.id)
                assertEquals("%PDF", File(p.pdfPath {}).inputStream().use { String(it.readNBytes(4)) })
                p.shownPage(0); p.shownPage(1); p.leave()
                until("the page on the server") { tv.api.book(pdf.id).progress?.place == 1 }
                assertEquals(Target(1), BookReading.open(tv.room, pdf.id, f.id).start)
                println("LIVE OK epub=${epub.title} chapters=${lengths.size} pdf=${pdf.title} pages=${p.pages}")
            }
        } finally {
            phone.scope.cancel(); tv.scope.cancel()
            root.deleteRecursively()
            Dispatchers.resetMain()
        }
    }
}
