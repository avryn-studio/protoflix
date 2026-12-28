package dev.protoflix.core.books

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.BookFurther
import dev.protoflix.core.api.BookMark
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.Wire
import dev.protoflix.core.api.addBookMark
import dev.protoflix.core.api.addBookNote
import dev.protoflix.core.api.addBookTime
import dev.protoflix.core.api.bookMarks
import dev.protoflix.core.api.bookNotes
import dev.protoflix.core.api.editBookNote
import dev.protoflix.core.api.removeBookMark
import dev.protoflix.core.api.removeBookNote
import dev.protoflix.core.api.saveBookProgress
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable

/** Whose book it is: a server, an account, a book. */
@Serializable
data class BookKey(val server: String, val account: String, val book: String)

/** What this device knows of a place, and has not told the server yet. */
@Serializable
data class LocalPlace(
    val key: BookKey,
    /** Where this device stands. */
    val at: BookProgress,
    /** The date of the last place of the server this device heard of; empty: of none. */
    val known: String = "",
    val unsent: Boolean = false,
    /** Read elsewhere meanwhile: the reader is asked, and nothing is sent until they answer. */
    val elsewhere: BookProgress? = null,
    val seenAt: Long = 0,
)

/**
 * Whether this place is further in the book than [o], as the server judges it: places compare within one file only;
 * from an edition to another, how much of the book was read does.
 */
fun BookProgress.beyond(o: BookProgress): Boolean = when {
    finished != o.finished -> finished
    file_id != null && file_id == o.file_id -> place > o.place || place == o.place && offset > o.offset
    else -> percent > o.percent + 0.001
}

/**
 * Where one stands in the books, shared with every other device. Each place is written here first, then sent; without a
 * network it waits. A device never takes the others back with it: when one of them read further, the server refuses,
 * and the person chooses. What was marked and how long one read wait in the same way.
 *
 * Saved as JSON through [load] and [save] (the app's settings).
 */
class Places(private val load: () -> String?, private val save: (String) -> Unit, private val now: () -> Long) {
    @Serializable
    private data class Saved(val places: List<LocalPlace> = emptyList(), val marks: List<Marked> = emptyList(), val times: List<Time> = emptyList())

    /** The marks of a book as this device shows them, and what the server has not heard yet. */
    @Serializable
    data class Marked(val key: BookKey, val bookmarks: List<BookMark> = emptyList(), val notes: List<BookNote> = emptyList(), val waiting: List<Change> = emptyList(), val seenAt: Long = 0)

    /** One thing done to the marks: added ([mark] or [note]), or [removed], or a note [edited]. [id]: whose. */
    @Serializable
    data class Change(val id: String, val mark: BookMark? = null, val note: BookNote? = null, val edited: Boolean = false, val removed: Boolean = false, val ofNote: Boolean = false)

    @Serializable
    private data class Time(val key: BookKey, val day: String, val seconds: Int)

    private val sending = Mutex()
    private val state = MutableStateFlow(load()?.let { runCatching { Wire.decodeFromString(Saved.serializer(), it) }.getOrNull() } ?: Saved())
    private val placesNow = MutableStateFlow(state.value.places)
    private val marksNow = MutableStateFlow(state.value.marks)
    val places: StateFlow<List<LocalPlace>> = placesNow.asStateFlow()
    val marks: StateFlow<List<Marked>> = marksNow.asStateFlow()

    private fun write(s: Saved) {
        // What waits is always kept; the rest only for the books read lately.
        val places = s.places.sortedByDescending { it.seenAt }.let { l -> l.filterIndexed { i, p -> i < KEPT || p.unsent } }
        val marks = s.marks.sortedByDescending { it.seenAt }.let { l -> l.filterIndexed { i, m -> i < KEPT || m.waiting.isNotEmpty() } }
        val kept = s.copy(places = places, marks = marks)
        state.value = kept
        placesNow.value = places
        marksNow.value = marks
        save(Wire.encodeToString(Saved.serializer(), kept))
    }

    fun find(key: BookKey): LocalPlace? = state.value.places.firstOrNull { it.key == key }

    private fun put(p: LocalPlace) = write(state.value.let { s -> s.copy(places = s.places.filterNot { it.key == p.key } + p.copy(seenAt = now())) })

    /* ---------- the place ---------- */

    /**
     * Opens a book: where to start. [server]: its place as just read; [online] false when it could not be. What this
     * device read without a network is not lost: it starts there, and another place is proposed when it is further.
     */
    fun open(key: BookKey, server: BookProgress?, online: Boolean = true): BookProgress? {
        val mine = find(key)
        if (!online) return mine?.at ?: server
        val date = server?.updated_at.orEmpty()
        if (mine == null || !mine.unsent) {
            if (server != null) put(LocalPlace(key, server, date)) else if (mine != null) write(state.value.copy(places = state.value.places - mine))
            return server
        }
        if (server == null || date == mine.known) {
            put(mine.copy(known = date, elsewhere = null))
            return mine.at
        }
        put(if (server.beyond(mine.at)) mine.copy(elsewhere = server) else mine.copy(known = date, elsewhere = null))
        return mine.at
    }

    /** The page shown now. Waits for [send]. */
    fun read(key: BookKey, at: BookProgress) {
        val mine = find(key)
        if (mine != null && mine.at.samePlace(at)) return
        put(mine?.copy(at = at, unsent = true) ?: LocalPlace(key, at, unsent = true))
    }

    /** The server's place, looked at again when the reader comes back to a book left open: another one is proposed. */
    fun heard(key: BookKey, server: BookProgress?) {
        val mine = find(key) ?: return
        if (server == null || server.updated_at == mine.known) return
        if (server.samePlace(mine.at)) put(mine.copy(at = server, known = server.updated_at, unsent = false, elsewhere = null))
        else put(mine.copy(elsewhere = server))
    }

    /** « Y aller »: the other place becomes this device's. */
    fun goThere(key: BookKey): BookProgress? {
        val mine = find(key) ?: return null
        val to = mine.elsewhere ?: return null
        put(mine.copy(at = to, known = to.updated_at, unsent = false, elsewhere = null))
        return to
    }

    /** « Rester ici »: this place is sent, knowing of the other this time. */
    fun stay(key: BookKey) {
        val mine = find(key) ?: return
        val other = mine.elsewhere ?: return
        put(mine.copy(known = other.updated_at, unsent = true, elsewhere = null))
    }

    /** Sends what waits of this book. */
    suspend fun send(api: Api, key: BookKey) = sending.withLock {
        while (true) {
            val mine = find(key) ?: return@withLock
            if (!mine.unsent || mine.elsewhere != null || api.baseUrl != key.server) return@withLock
            try {
                val kept = api.saveBookProgress(key.book, mine.at, mine.known)
                val after = find(key) ?: return@withLock
                val moved = after.at != mine.at
                put(after.copy(known = kept.updated_at, unsent = moved))
                if (!moved) return@withLock
            } catch (e: BookFurther) {
                find(key)?.let { put(if (e.at.samePlace(it.at)) it.copy(at = e.at, known = e.at.updated_at, unsent = false) else it.copy(elsewhere = e.at)) }
                return@withLock
            } catch (e: ApiError) {
                // The book is gone, or this place is no place of it: it would be refused for ever.
                if (e.status == 404 || e.status == 400 || e.status == 422) find(key)?.let { put(it.copy(unsent = false)) }
                else throw e
                return@withLock
            }
        }
    }

    /* ---------- bookmarks and notes ---------- */

    fun marked(key: BookKey): Marked = state.value.marks.firstOrNull { it.key == key } ?: Marked(key)

    private fun put(m: Marked) = write(state.value.let { s -> s.copy(marks = s.marks.filterNot { it.key == m.key } + m.copy(seenAt = now())) })

    private fun newId() = LOCAL + now().toString(36) + "-" + (state.value.marks.sumOf { it.waiting.size } + state.value.marks.sumOf { it.bookmarks.size + it.notes.size })

    fun add(key: BookKey, mark: BookMark): BookMark {
        val m = mark.copy(id = newId())
        marked(key).let { put(it.copy(bookmarks = it.bookmarks + m, waiting = it.waiting + Change(m.id, mark = m))) }
        return m
    }

    fun add(key: BookKey, note: BookNote): BookNote {
        val n = note.copy(id = newId())
        marked(key).let { put(it.copy(notes = it.notes + n, waiting = it.waiting + Change(n.id, note = n, ofNote = true))) }
        return n
    }

    /** The server's names for what was made here. A screen may still hold the first one: a note is written slower than sent. */
    private val named = mutableMapOf<String, String>()
    private fun nameOf(id: String) = named[id] ?: id

    fun edit(key: BookKey, note: BookNote) = write(key, note.copy(id = nameOf(note.id)))

    private fun write(key: BookKey, note: BookNote) = marked(key).let { m ->
        put(m.copy(
            notes = m.notes.map { if (it.id == note.id) note else it },
            waiting = m.waiting.filterNot { it.edited && it.id == note.id } + Change(note.id, note = note, edited = true, ofNote = true),
        ))
    }

    fun removeMark(key: BookKey, mark: String) = marked(key).let { m -> val id = nameOf(mark); put(m.copy(bookmarks = m.bookmarks.filterNot { it.id == id }, waiting = m.waiting.without(id, false))) }
    fun removeNote(key: BookKey, note: String) = marked(key).let { m -> val id = nameOf(note); put(m.copy(notes = m.notes.filterNot { it.id == id }, waiting = m.waiting.without(id, true))) }

    // Never told to the server: nothing to take back. Unless it is being told right now: then its removal waits for its name.
    private fun List<Change>.without(id: String, note: Boolean): List<Change> =
        if (id.startsWith(LOCAL) && telling != id) filterNot { it.id == id } else filterNot { it.id == id && it.edited } + Change(id, removed = true, ofNote = note)

    private var telling: String? = null

    /** Tells the server what waits, in order, then reads the marks again: another device may have added some. */
    suspend fun syncMarks(api: Api, key: BookKey) = sending.withLock {
        if (api.baseUrl != key.server) return@withLock
        while (true) {
            val c = marked(key).waiting.firstOrNull() ?: break
            telling = c.id
            var name: String? = null
            try {
                when {
                    c.removed && c.ofNote -> api.removeBookNote(key.book, c.id)
                    c.removed -> api.removeBookMark(key.book, c.id)
                    c.edited && c.note != null -> api.editBookNote(key.book, c.id, c.note.color, c.note.note)
                    c.note != null -> name = api.addBookNote(key.book, c.note).id
                    c.mark != null -> name = api.addBookMark(key.book, c.mark).id
                }
            } catch (e: ApiError) {
                // Refused for good (gone, too many): said no more. Anything else is tried again later.
                if (e.status !in listOf(400, 404, 409, 413, 422)) throw e
            } finally {
                telling = null
            }
            name?.let { named[c.id] = it }
            val m = marked(key)
            fun id(old: String) = if (name != null && old == c.id) name else old
            put(m.copy(
                bookmarks = m.bookmarks.map { it.copy(id = id(it.id)) }, notes = m.notes.map { it.copy(id = id(it.id)) },
                waiting = (m.waiting - c).map { w -> w.copy(id = id(w.id), note = w.note?.let { it.copy(id = id(it.id)) }) },
            ))
        }
        val bookmarks = api.bookMarks(key.book)
        val notes = api.bookNotes(key.book)
        // Something was done meanwhile: it is on the screen already, the next look brings the rest.
        if (marked(key).waiting.isEmpty()) put(Marked(key, bookmarks, notes))
    }

    /* ---------- the time spent reading ---------- */

    fun spent(key: BookKey, day: String, seconds: Int) {
        val s = state.value
        val before = s.times.firstOrNull { it.key == key && it.day == day }
        write(s.copy(times = (if (before == null) s.times else s.times - before) + Time(key, day, seconds + (before?.seconds ?: 0))))
    }

    private suspend fun sendTimes(api: Api, account: String) {
        for (t in state.value.times.filter { it.key.server == api.baseUrl && it.key.account == account }) {
            val part = minOf(t.seconds, 3600)
            try {
                api.addBookTime(t.key.book, t.day, part)
            } catch (e: ApiError) {
                if (e.status !in listOf(400, 404, 422)) throw e
            }
            val now = state.value
            write(now.copy(times = now.times.mapNotNull { if (it.key == t.key && it.day == t.day) it.copy(seconds = it.seconds - part).takeIf { x -> x.seconds > 0 } else it }))
        }
    }

    /* ---------- everything ---------- */

    /** Everything that waits for this account, once the server answers. */
    suspend fun sync(api: Api, account: String) {
        val s = state.value
        for (p in s.places) if (p.unsent && p.elsewhere == null && p.key.server == api.baseUrl && p.key.account == account) send(api, p.key)
        for (m in s.marks) if (m.waiting.isNotEmpty() && m.key.server == api.baseUrl && m.key.account == account) syncMarks(api, m.key)
        sending.withLock { sendTimes(api, account) }
    }

    /** Whether something waits: the app then tries again. */
    fun waits(server: String, account: String): Boolean = state.value.let { s ->
        s.places.any { it.unsent && it.elsewhere == null && it.key.server == server && it.key.account == account } ||
            s.marks.any { it.waiting.isNotEmpty() && it.key.server == server && it.key.account == account } ||
            s.times.any { it.key.server == server && it.key.account == account }
    }

    /** The same server answers at another address. */
    fun follow(from: String, to: String) = change { if (it.server == from) it.copy(server = to) else it }

    /** The person left that server. */
    fun drop(server: String) = change { it.takeIf { k -> k.server != server } }

    private fun change(f: (BookKey) -> BookKey?) = state.value.let { s ->
        write(Saved(
            s.places.mapNotNull { p -> f(p.key)?.let { p.copy(key = it) } },
            s.marks.mapNotNull { m -> f(m.key)?.let { m.copy(key = it) } },
            s.times.mapNotNull { t -> f(t.key)?.let { t.copy(key = it) } },
        ))
    }

    private companion object {
        const val KEPT = 100
        const val LOCAL = "local-"
    }
}

private fun BookProgress.samePlace(o: BookProgress) = file_id == o.file_id && place == o.place && offset == o.offset && finished == o.finished
