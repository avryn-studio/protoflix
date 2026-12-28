package dev.protoflix.core.books

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookContent
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookMark
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.book
import dev.protoflix.core.api.bookContent
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** What the books need of the app around them, the same for every screen. */
class BookRoom(
    val places: Places,
    val shelf: BookShelf,
    /** Lives as long as the app: the last page is told even as its screen closes. Runs on the main thread. */
    val scope: CoroutineScope,
    /** The server of the session, null without one. */
    val api: () -> Api?,
    val account: () -> String?,
    val server: () -> String?,
    val now: () -> Long,
    /** The zone's offset from UTC at a moment, in milliseconds. */
    val offsetMs: (Long) -> Long,
    val load: (String) -> String?,
    val save: (String, String) -> Unit,
) {
    fun key(book: String): BookKey? = BookKey(server() ?: return null, account() ?: return null, book)

    private var working: Job? = null

    /** Tells the server what waits and fetches the books to keep, one round at a time; again a little later when cut short. */
    fun sync() {
        if (working?.isActive == true) return
        working = scope.launch {
            repeat(ROUNDS) { round ->
                val api = api() ?: return@launch
                val account = account() ?: return@launch
                try {
                    places.sync(api, account)
                    shelf.fetch(api, account)
                    if (!places.waits(api.baseUrl, account)) return@launch
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Unreachable) {
                } catch (_: Exception) {
                    // Refused (the book is locked now, no room left on the device): said on its card, asked again by hand.
                    if (round == ROUNDS - 1) shelf.of(api.baseUrl, account).filter { it.state == KeptBook.FETCHING }.forEach { shelf.failed(it.key) }
                }
                delay(5_000L shl round)
            }
        }
    }

    private companion object { const val ROUNDS = 5 }
}

/** A book that cannot be opened, and why: `locked` by its seller, `password`, `none` (no file that reads). */
class BookClosed(val why: String) : Exception(why)

/**
 * A book open on this device: where it starts, where one is, what is marked, how long it takes. The same for the phone
 * and the television; each only draws it.
 */
class BookReading private constructor(
    private val room: BookRoom,
    val key: BookKey,
    val book: Book,
    val file: BookFile,
    val content: BookContent,
    private val online: Boolean,
    private val from: BookProgress?,
) {
    val pdf: Boolean get() = file.format == BookFile.PDF
    val lines: List<TocLine> = flatten(content.toc)
    /** Asked once the pages of a PDF are known: another edition is reached by its share. */
    val start: Target get() = from?.let(::targetOf) ?: Target(0)

    /** Of a PDF, once the device opened it: the server may not have counted. */
    var pages: Int = content.pages

    private val shownNow = MutableStateFlow<Shown?>(null)
    val shown: StateFlow<Shown?> = shownNow.asStateFlow()

    /** Read elsewhere meanwhile: « y aller » or « rester ». */
    val elsewhere: Flow<BookProgress?> = room.places.places.map { l -> l.firstOrNull { it.key == key }?.elsewhere }.distinctUntilChanged()
    private fun Places.Marked.mine() = copy(bookmarks = bookmarks.filter { it.file_id == file.id }.sortedWith(compareBy({ it.place }, { it.offset })), notes = notes.filter { it.file_id == file.id }.sortedWith(compareBy({ it.place }, { it.offset })))
    val marks: Flow<Places.Marked> = room.places.marks.map { l -> (l.firstOrNull { it.key == key } ?: Places.Marked(key)).mine() }.distinctUntilChanged()

    var pace: Int = paceOf(room.load(PACE))
        private set
    private var since = 0L
    private var done = false
    private var saving: Job? = null
    private val time = ReadingTime(room.now, room.offsetMs) { day, seconds -> room.places.spent(key, day, seconds) }

    init {
        // The marks of the other devices, and what this one had not told.
        if (online) room.scope.launch { quietly { room.places.syncMarks(it, key) } }
    }

    /** Where a place of the account is in this file: another edition of the book opens about as far. */
    fun targetOf(p: BookProgress): Target = when {
        p.file_id == file.id -> Target(p.place, p.offset)
        pdf -> Target(pageAt(p.percent, pages))
        else -> placeAt(content.lengths, p.percent)
    }

    fun chapters(): Chapters = room.shelf.chapters(key, file.id) ?: OnlineChapters(room.api() ?: throw Unreachable(IllegalStateException("no server")), key.book, file.id)

    suspend fun pdfPath(progress: (Long) -> Unit): String = room.shelf.pdfToRead(room.api().takeIf { online }, key, file, progress) ?: throw Unreachable(IllegalStateException("no server"))

    /** A page on the screen. */
    fun shown(s: Shown) {
        val before = shownNow.value
        shownNow.value = s
        time.sign()
        val at = room.now()
        if (before == null) {
            since = at
            return // Opening a book moves nothing.
        }
        if (before.place == s.place && before.offset == s.offset && before.until == s.until && before.end == s.end) return
        val learnt = learnPace(pace, before, s, at - since)
        since = at
        if (learnt != pace) {
            pace = learnt
            room.save(PACE, learnt.toString())
        }
        // The last page seen through a search or the slider is not the book read.
        val finished = s.end && (follows(before, s) || (done && before.end))
        val kept = room.places.find(key)?.at?.takeIf { it.file_id == file.id }
        // Turned on its side, or in other letters, the page may start before the place kept, which is still on it.
        val still = kept != null && kept.place == s.place && (kept.offset == s.offset || kept.offset in s.offset until s.until)
        if (still && finished == done) return
        done = finished
        write(s)
    }

    fun shownPage(page: Int) = shown(Shown(page, 0, 1, pagePercent(page, pages), 0, 1, page >= pages - 1))

    /** One went past the last page. */
    fun finish() {
        val s = shownNow.value ?: return
        done = true
        write(s)
        tell()
    }

    private fun write(s: Shown) {
        room.places.read(key, BookProgress(file.id, s.place, s.offset, s.percent, done))
        saving?.cancel()
        saving = room.scope.launch {
            delay(SAVE_MS)
            quietly { room.places.send(it, key) }
        }
    }

    private fun tell() {
        saving?.cancel()
        saving = room.scope.launch {
            quietly {
                room.places.send(it, key)
                room.places.sync(it, key.account)
            }
        }
    }

    /** The other place: where to go. */
    fun goThere(): Target? = room.places.goThere(key)?.let(::targetOf)

    fun stay() {
        room.places.stay(key)
        tell()
    }

    /** The screen goes, or the app does: what was read is told. */
    fun leave() {
        time.leave()
        tell()
    }

    /** Back in front of a book left open: it may have gone on elsewhere. */
    fun back() {
        time.sign()
        room.scope.launch { quietly { api -> room.places.heard(key, api.book(key.book).progress) } }
    }

    /** Without a network everything waits; [BookRoom.sync] tells it later. */
    private suspend fun quietly(f: suspend (Api) -> Unit) {
        try {
            room.api()?.let { f(it) }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
        }
    }

    /** The name of where one is in the contents; null before the first entry. */
    fun titleAt(place: Int, offset: Int): String? = lines.getOrNull(entryAt(lines, place, offset))?.title?.ifBlank { null }

    /** Minutes left in the chapter and in the book; null when nothing says so (pictures, a PDF). */
    fun left(s: Shown): Pair<Int, Int>? = if (pdf || content.fixed || content.lengths.none { it > 400 }) null else minutesLeft(content.lengths, s, pace)

    /* ---------- marks ---------- */

    /** The bookmarks of the page shown. */
    fun marked(s: Shown, marks: List<BookMark>): List<BookMark> = marks.filter { it.place == s.place && (pdf || it.offset == s.offset || it.offset in s.offset until s.until) }

    /** Puts a bookmark on the page shown, or takes off those it has; true when put. */
    fun toggleMark(marks: List<BookMark>): Boolean {
        val s = shownNow.value ?: return false
        val here = marked(s, marks)
        if (here.isEmpty()) room.places.add(key, BookMark("", file.id, s.place, s.offset, s.percent, (titleAt(s.place, s.offset)?.let { "$it · " }.orEmpty() + s.text).take(120)))
        else here.forEach { room.places.removeMark(key, it.id) }
        tell()
        return here.isEmpty()
    }

    fun removeMark(id: String) { room.places.removeMark(key, id); tell() }

    fun highlight(p: Passage, color: String): BookNote? {
        val s = shownNow.value ?: return null
        return room.places.add(key, BookNote("", file.id, s.place, p.offset, p.length, percentAt(content.lengths, s.place, p.offset), color, p.text.take(4000))).also { tell() }
    }

    fun edit(n: BookNote) { room.places.edit(key, n); tell() }
    fun removeNote(id: String) { room.places.removeNote(key, id); tell() }

    companion object {
        private const val SAVE_MS = 1200L
        private const val PACE = "books_pace"

        /**
         * Opens [book]: from the server, or from the device when it is kept there. [fileId]: another of its files than
         * the one being read; [fresh]: from the beginning.
         */
        suspend fun open(room: BookRoom, bookId: String, fileId: String? = null, fresh: Boolean = false): BookReading {
            val key = room.key(bookId) ?: throw Unreachable(IllegalStateException("no server"))
            val kept = room.shelf.find(key, fileId)?.takeIf { it.state == KeptBook.KEPT }
            val api = room.api()
            val book = try {
                api?.book(bookId)
            } catch (e: Unreachable) {
                if (kept == null) throw e else null
            }
            val online = book != null
            val b = book ?: kept?.book ?: throw Unreachable(IllegalStateException("no server"))
            // Without a network, the file kept is the one there is.
            val file = (if (online) b.readable.firstOrNull { it.id == fileId } ?: b.toRead else kept?.file)
                ?: throw BookClosed(if (b.files.any { it.state == "protected" }) "locked" else "none")
            val content = room.shelf.content(key, file.id) ?: (api ?: throw Unreachable(IllegalStateException("no server"))).bookContent(bookId, file.id)
            val at = room.places.open(key, book?.progress, online)
            return BookReading(room, key, b, file, content, online, at.takeIf { !fresh && it?.finished != true })
        }
    }
}
