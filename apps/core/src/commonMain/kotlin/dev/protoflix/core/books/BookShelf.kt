package dev.protoflix.core.books

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookChapter
import dev.protoflix.core.api.BookContent
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookResource
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.bookChapter
import dev.protoflix.core.api.bookContent
import dev.protoflix.core.api.bookFile
import dev.protoflix.core.api.bookResource
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable

/** The app's own folder for books: no other app reads it. Paths are relative, `/` between their parts. */
interface BookDisk {
    fun read(path: String): ByteArray?
    /** The whole file or nothing: a write cut short leaves the one before. */
    fun write(path: String, bytes: ByteArray)
    fun begin(path: String): BookWriter
    /** The bytes under this path; 0 when nothing is there. */
    fun size(path: String): Long
    fun delete(path: String)
    /** The names in a folder, the oldest first. */
    fun list(path: String): List<String>
    /** Used now: it goes last in [list]. */
    fun touch(path: String)
    /** The address of a file for the system's own readers. */
    fun local(path: String): String
}

interface BookWriter {
    fun write(bytes: ByteArray, count: Int)
    fun done()
    fun drop()
}

/** A book kept on the device. [state]: `fetching` (goes on when the app is open), `kept`, `failed`. */
@Serializable
data class KeptBook(
    val key: BookKey,
    val file: BookFile,
    val book: Book,
    val state: String = FETCHING,
    /** 0 to 1. */
    val done: Float = 0f,
    val bytes: Long = 0,
    /** Its folder: named when asked, it stays when the server answers at another address. */
    val dir: String = "",
) {
    companion object {
        const val FETCHING = "fetching"
        const val KEPT = "kept"
        const val FAILED = "failed"
    }
}

/**
 * The books on this device: those kept to be read without a network, and the last PDF opened. Of an EPUB, the chapters
 * cleaned by the server and their pictures, never the raw archive; of a PDF, its file.
 */
class BookShelf(load: () -> String?, private val save: (String) -> Unit, private val disk: BookDisk) {
    @Serializable
    private data class Saved(val items: List<KeptBook> = emptyList())

    private val state = MutableStateFlow(load()?.let { runCatching { Wire.decodeFromString(Saved.serializer(), it) }.getOrNull() }?.items ?: emptyList())
    val items: StateFlow<List<KeptBook>> = state.asStateFlow()

    fun of(server: String, account: String) = state.value.filter { it.key.server == server && it.key.account == account }
    fun find(key: BookKey, file: String? = null) = state.value.firstOrNull { it.key == key && (file == null || it.file.id == file) }

    private fun write(items: List<KeptBook>) {
        state.value = items
        save(Wire.encodeToString(Saved.serializer(), Saved(items)))
    }

    private fun update(k: KeptBook, f: (KeptBook) -> KeptBook) = write(state.value.map { if (it.key == k.key && it.file.id == k.file.id) f(it) else it })

    /** The folder of a book's file: the server's words name nothing on the disk, ids alone do. */
    private fun folder(key: BookKey, file: String): String {
        check(SAFE_ID.matches(key.book) && SAFE_ID.matches(file) && SAFE_ID.matches(key.account)) { "not an id" }
        return "kept/${hash(key.server)}-${key.account}/${key.book}/$file"
    }

    /** Marks the book as to be kept; [fetch] brings it. */
    fun want(key: BookKey, book: Book, file: BookFile) {
        val dir = folder(key, file.id)
        val before = find(key, file.id)
        if (before?.state == KeptBook.KEPT) return
        if (before == null) write(state.value + KeptBook(key, file, book, dir = dir)) else update(before) { it.copy(state = KeptBook.FETCHING) }
    }

    /** Fetches what is missing of the books to keep: cut short, it goes on from there next time. */
    suspend fun fetch(api: Api, account: String) {
        for (k in of(api.baseUrl, account)) if (k.state == KeptBook.FETCHING) fetch(api, k)
    }

    private suspend fun fetch(api: Api, k: KeptBook) {
        val dir = k.dir
        fun wanted() = find(k.key, k.file.id) != null
        fun say(done: Float) { if (wanted()) update(k) { it.copy(done = done) } }
        val content = api.bookContent(k.key.book, k.file.id)
        if (k.file.format == BookFile.PDF) {
            pdf(api, k.key.book, k.file.id, "$dir/$PDF") { if (k.file.size_bytes > 0) say((it.toFloat() / k.file.size_bytes).coerceAtMost(1f)) }
        } else {
            val seen = HashSet<Int>()
            for (n in content.lengths.indices) {
                if (!wanted()) return
                val chapter = withContext(Dispatchers.Default) { read(dir, n) } ?: api.bookChapter(k.key.book, k.file.id, n).also { c ->
                    // Its pictures first: a chapter here is whole.
                    for (r in c.resources) if (seen.add(r) && withContext(Dispatchers.Default) { disk.size("$dir/r$r") } == 0L) {
                        api.bookResource(k.key.book, k.file.id, r)?.let { withContext(Dispatchers.Default) { disk.write("$dir/r$r", pack(it)) } }
                    }
                    withContext(Dispatchers.Default) { disk.write("$dir/c$n", Wire.encodeToString(BookChapter.serializer(), c).encodeToByteArray()) }
                }
                seen += chapter.resources
                say((n + 1f) / content.lengths.size)
            }
        }
        val bytes = withContext(Dispatchers.Default) {
            disk.write("$dir/$CONTENT", Wire.encodeToString(BookContent.serializer(), content).encodeToByteArray())
            disk.size(dir)
        }
        // Taken off meanwhile: what was just written goes too.
        if (wanted()) update(k) { it.copy(state = KeptBook.KEPT, done = 1f, bytes = bytes) } else withContext(Dispatchers.Default) { disk.delete(dir) }
    }

    fun failed(key: BookKey) { find(key)?.let { k -> update(k) { it.copy(state = KeptBook.FAILED) } } }

    private fun read(dir: String, n: Int): BookChapter? =
        disk.read("$dir/c$n")?.let { runCatching { Wire.decodeFromString(BookChapter.serializer(), it.decodeToString()) }.getOrNull() }

    /** What a kept book is made of; null when it is not all here. */
    suspend fun content(key: BookKey, file: String): BookContent? = withContext(Dispatchers.Default) {
        val k = find(key, file)?.takeIf { it.state == KeptBook.KEPT } ?: return@withContext null
        disk.read("${k.dir}/$CONTENT")?.let { runCatching { Wire.decodeFromString(BookContent.serializer(), it.decodeToString()) }.getOrNull() }
    }

    /** The chapters of a kept book; null when it is not here. */
    fun chapters(key: BookKey, file: String): Chapters? {
        val dir = find(key, file)?.takeIf { it.state == KeptBook.KEPT }?.dir ?: return null
        return object : Chapters {
            override suspend fun chapter(n: Int) = withContext(Dispatchers.Default) { read(dir, n) ?: error("missing chapter") }
            override suspend fun resource(id: Int) = withContext(Dispatchers.Default) { disk.read("$dir/r$id")?.let(::unpack) }
        }
    }

    /** The file of a PDF to read: the one kept, else fetched whole now, and held for the next time (the last few only). */
    suspend fun pdfToRead(api: Api?, key: BookKey, file: BookFile, progress: (Long) -> Unit): String? {
        find(key, file.id)?.takeIf { it.state == KeptBook.KEPT }?.let { return disk.local("${it.dir}/$PDF") }
        if (api == null) return null
        // A file replaced on the server has another size, and is fetched again.
        check(SAFE_ID.matches(file.id)) { "not an id" }
        val name = "read/${hash(key.server)}-${file.id}-${file.size_bytes}.pdf"
        if (withContext(Dispatchers.Default) { disk.size(name) } == 0L) pdf(api, key.book, file.id, name, progress)
        withContext(Dispatchers.Default) {
            disk.touch(name)
            // The one being read is the last of the list.
            val all = disk.list("read")
            var room = READ_BYTES
            all.reversed().forEachIndexed { i, f ->
                room -= disk.size("read/$f")
                if (i > 0 && room < 0) disk.delete("read/$f")
            }
        }
        return disk.local(name)
    }

    private suspend fun pdf(api: Api, book: String, file: String, to: String, progress: (Long) -> Unit) {
        val w = withContext(Dispatchers.Default) { disk.begin(to) }
        var whole = false
        try {
            withContext(Dispatchers.Default) { api.bookFile(book, file, w::write, progress) }
            withContext(Dispatchers.Default) { w.done() }
            whole = true
        } finally {
            if (!whole) w.drop()
        }
    }

    fun remove(key: BookKey) = removeAll { it.key == key }

    /** The books of anyone but [account] of [server], who will not see them. */
    fun others(server: String?, account: String?) = state.value.filter { it.key.server != server || it.key.account != account }
    fun dropOthers(server: String?, account: String?) = removeAll { it.key.server != server || it.key.account != account }

    /** The same server answers at another address. */
    fun follow(from: String, to: String) = write(state.value.map { if (it.key.server == from) it.copy(key = it.key.copy(server = to)) else it })

    fun drop(server: String) = removeAll { it.key.server == server }

    private fun removeAll(gone: (KeptBook) -> Boolean) {
        val out = state.value.filter(gone)
        write(state.value - out.toSet())
        for (k in out) disk.delete(k.dir)
        if (state.value.isEmpty()) disk.delete("read")
    }

    private companion object {
        const val CONTENT = "content"
        const val PDF = "book.pdf"
        const val READ_BYTES = 300L shl 20
        val SAFE_ID = Regex("[A-Za-z0-9_-]{1,64}")

        fun hash(s: String): String = s.fold(1125899906842597L) { h, c -> 31 * h + c.code }.toULong().toString(36)

        /** A type, a line's end, the bytes. */
        fun pack(r: BookResource) = r.type.take(200).replace('\n', ' ').encodeToByteArray() + byteArrayOf(10) + r.bytes
        fun unpack(b: ByteArray): BookResource = b.indexOf(10).let { BookResource(b.decodeToString(0, maxOf(0, it)), b.copyOfRange(it + 1, b.size)) }
    }
}

/** The chapters from the server. */
class OnlineChapters(private val api: Api, private val book: String, private val file: String) : Chapters {
    override suspend fun chapter(n: Int) = api.bookChapter(book, file, n)
    override suspend fun resource(id: Int) = api.bookResource(book, file, id)
}
