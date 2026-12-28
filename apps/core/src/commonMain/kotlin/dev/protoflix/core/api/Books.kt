package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.serializer

/* The books of the server (ADR 0073), as the site reads them. */

@Serializable
data class BookAuthor(val name: String, val key: String = "")

@Serializable
data class BookSeries(val name: String, val key: String = "", val index: Double? = null)

/** Where the account stands in a book, on whichever device. [place]: chapter of an EPUB, page of a PDF, from 0. */
@Serializable
data class BookProgress(
    val file_id: String? = null,
    val place: Int = 0,
    /** In the chapter's text, in UTF-16 units; 0 in a PDF. */
    val offset: Int = 0,
    val percent: Double = 0.0,
    val finished: Boolean = false,
    /** Names this place: see [saveBookProgress]. */
    val updated_at: String = "",
)

@Serializable
data class Book(
    val id: String,
    val title: String,
    val authors: List<BookAuthor> = emptyList(),
    val series: BookSeries? = null,
    val year: Int? = null,
    val language: String = "",
    val cover_url: String? = null,
    val formats: List<String> = emptyList(),
    val progress: BookProgress? = null,
    // Of a book asked alone.
    val publisher: String = "",
    val synopsis: String = "",
    val subjects: List<String> = emptyList(),
    val files: List<BookFile> = emptyList(),
) {
    /** The files that open, the one to propose first: an EPUB fits any screen. */
    val readable: List<BookFile> get() = files.filter { it.state == "ready" && (it.format == BookFile.EPUB || it.format == BookFile.PDF) }
        .sortedBy { if (it.format == BookFile.EPUB) 0 else 1 }

    /** The file to open: the one being read, else the first. */
    val toRead: BookFile? get() = readable.firstOrNull { it.id == progress?.file_id && progress.finished.not() } ?: readable.firstOrNull()
}

@Serializable
data class BookFile(
    val id: String,
    val format: String,
    /** ready, protected, unreadable. */
    val state: String = "ready",
    val problem: String = "",
    val size_bytes: Long = 0,
    /** Chapters of an EPUB. */
    val pages: Int = 0,
) {
    companion object {
        const val EPUB = "epub"
        const val PDF = "pdf"
    }
}

@Serializable
data class BookPage(val items: List<Book> = emptyList(), val next_cursor: String? = null, val total: Int = 0)

@Serializable
data class BookToc(val title: String = "", val chapter: Int = -1, val offset: Int = 0, val children: List<BookToc> = emptyList())

/** What an open book is made of. [lengths]: letters of each chapter. */
@Serializable
data class BookContent(
    val format: String,
    val pages: Int = 0,
    val lengths: List<Int> = emptyList(),
    val toc: List<BookToc> = emptyList(),
    val rtl: Boolean = false,
    val fixed: Boolean = false,
    val password: Boolean = false,
)

/** A chapter cleaned by the server: no script, no address left in it. */
@Serializable
data class BookChapter(
    val html: String,
    val styles: List<String> = emptyList(),
    val resources: List<Int> = emptyList(),
    val body_class: String = "",
    val language: String = "",
    val direction: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val length: Int = 0,
)

/** A picture or a font of a book. */
class BookResource(val type: String, val bytes: ByteArray)

@Serializable
data class BookMark(
    val id: String,
    val file_id: String? = null,
    val place: Int = 0,
    val offset: Int = 0,
    val percent: Double = 0.0,
    val label: String = "",
)

/** A highlighted passage, with or without words of its own. */
@Serializable
data class BookNote(
    val id: String,
    val file_id: String? = null,
    val place: Int = 0,
    val offset: Int = 0,
    val length: Int = 0,
    val percent: Double = 0.0,
    /** yellow, green, blue, pink. */
    val color: String = "yellow",
    val quote: String = "",
    val note: String = "",
)

@Serializable
data class BookHit(val chapter: Int, val offset: Int, val length: Int, val before: String = "", val match: String = "", val after: String = "")

@Serializable
data class BookHits(val hits: List<BookHit>, val more: Boolean = false)

@Serializable
internal data class PlaceBody(val file_id: String?, val place: Int, val offset: Int, val percent: Double, val finished: Boolean)

@Serializable
internal data class MarkBody(val file_id: String?, val place: Int, val offset: Int, val percent: Double, val label: String)

@Serializable
internal data class NoteBody(
    val file_id: String?, val place: Int, val offset: Int, val percent: Double, val length: Int, val color: String, val quote: String, val note: String,
)

@Serializable
internal data class NoteEdit(val color: String, val note: String)

@Serializable
internal data class TimeBody(val day: String, val seconds: Int)

@Serializable
private data class Items<T>(val items: List<T> = emptyList())

private const val ROOT = "/api/v1/books"
private fun Api.of(id: String) = "$ROOT/${esc(id)}"
private fun Api.of(id: String, file: String) = "$ROOT/${esc(id)}/files/${esc(file)}"

/** A page of the books, by [sort] (recent, title, author, read); [state]: reading, finished, unread. 404 on a server without books. */
suspend fun Api.books(sort: String = "added", state: String? = null, q: String = "", author: String? = null, series: String? = null, cursor: String? = null, limit: Int = 60): BookPage {
    val path = buildString {
        append(ROOT).append("?limit=").append(limit).append("&sort=").append(esc(sort))
        for ((k, v) in listOf("state" to state, "q" to q, "author" to author, "series" to series, "cursor" to cursor)) if (!v.isNullOrEmpty()) append('&').append(k).append('=').append(esc(v))
    }
    return get(path, BookPage.serializer())
}

suspend fun Api.booksReading(): List<Book> = get("$ROOT/reading?limit=20", Items.serializer(Book.serializer())).items

suspend fun Api.book(id: String): Book = get(of(id), Book.serializer())

suspend fun Api.bookContent(id: String, file: String): BookContent = get("${of(id, file)}/content", BookContent.serializer())

suspend fun Api.bookChapter(id: String, file: String, n: Int): BookChapter = get("${of(id, file)}/chapters/$n", BookChapter.serializer())

/** Null when the book lacks it: its place stays empty. */
suspend fun Api.bookResource(id: String, file: String, n: Int): BookResource? = try {
    raw("GET", "${of(id, file)}/resources/$n").use { BookResource(it.header("Content-Type").orEmpty(), it.readBytes()) }
} catch (e: ApiError) {
    if (e.status == 404) null else throw e
}

/** The whole file, read as it comes: [write] gets each piece, [progress] the bytes so far. */
suspend fun Api.bookFile(id: String, file: String, write: (ByteArray, Int) -> Unit, progress: (Long) -> Unit = {}) = download(of(id, file), write, progress)

suspend fun Api.bookSearch(id: String, file: String, q: String): BookHits = get("${of(id, file)}/search?q=${esc(q)}", BookHits.serializer())

/**
 * Keeps where the account stands. [known]: the date of the last place this device heard of, empty for none. When another
 * device went further since, nothing changes and [BookFurther] tells where (409 `book_further`). A server older than the
 * rule takes the last place said.
 */
suspend fun Api.saveBookProgress(id: String, p: BookProgress, known: String): BookProgress = try {
    call(
        "PUT", "${of(id)}/progress?known=${esc(known.ifEmpty { "none" })}",
        Wire.encodeToString(PlaceBody.serializer(), PlaceBody(p.file_id, p.place, p.offset, p.percent.coerceIn(0.0, 1.0), p.finished)), BookProgress.serializer(),
    )!!
} catch (e: ApiError) {
    val at = e.progress
    if (e.code == "book_further" && at != null) throw BookFurther(at)
    throw e
}

/** The book was read further on another device: [at] is there. */
class BookFurther(val at: BookProgress) : Exception("book_further")

suspend fun Api.clearBookProgress(id: String) { call("DELETE", "${of(id)}/progress", null, reader = String.serializer()) }

suspend fun Api.bookMarks(id: String): List<BookMark> = get("${of(id)}/bookmarks", Items.serializer(BookMark.serializer())).items

suspend fun Api.addBookMark(id: String, m: BookMark): BookMark =
    call("POST", "${of(id)}/bookmarks", Wire.encodeToString(MarkBody.serializer(), MarkBody(m.file_id, m.place, m.offset, m.percent, m.label)), BookMark.serializer())!!

suspend fun Api.removeBookMark(id: String, mark: String) { call("DELETE", "${of(id)}/bookmarks/${esc(mark)}", null, reader = String.serializer()) }

suspend fun Api.bookNotes(id: String): List<BookNote> = get("${of(id)}/notes", Items.serializer(BookNote.serializer())).items

suspend fun Api.addBookNote(id: String, n: BookNote): BookNote =
    call("POST", "${of(id)}/notes", Wire.encodeToString(NoteBody.serializer(), NoteBody(n.file_id, n.place, n.offset, n.percent, n.length, n.color, n.quote, n.note)), BookNote.serializer())!!

suspend fun Api.editBookNote(id: String, note: String, color: String, text: String): BookNote =
    call("PATCH", "${of(id)}/notes/${esc(note)}", Wire.encodeToString(NoteEdit.serializer(), NoteEdit(color, text)), BookNote.serializer())!!

suspend fun Api.removeBookNote(id: String, note: String) { call("DELETE", "${of(id)}/notes/${esc(note)}", null, reader = String.serializer()) }

suspend fun Api.addBookTime(id: String, day: String, seconds: Int) {
    call("POST", "${of(id)}/time", Wire.encodeToString(TimeBody.serializer(), TimeBody(day, seconds)), reader = String.serializer())
}
