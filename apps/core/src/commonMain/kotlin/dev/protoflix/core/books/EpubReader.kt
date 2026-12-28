package dev.protoflix.core.books

import dev.protoflix.core.api.BookChapter
import dev.protoflix.core.api.BookContent
import dev.protoflix.core.api.BookHit
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.BookResource
import dev.protoflix.core.api.Wire
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import kotlin.coroutines.CoroutineContext
import kotlin.io.encoding.Base64

/** Where the chapters come from: the server, or the device when the book is kept. */
interface Chapters {
    suspend fun chapter(n: Int): BookChapter
    /** Null when the book lacks it. */
    suspend fun resource(id: Int): BookResource?
}

/** A place of the page, in CSS pixels: the screen's own dp. */
data class Box(val left: Float, val top: Float, val width: Float, val height: Float)

/** Words chosen in the chapter. */
data class Passage(val offset: Int, val length: Int, val text: String, val box: Box?)

/** What the reader does with the page, beyond turning it. */
interface EpubListener {
    /** Past the last page of the book. */
    fun onEnd() {}
    /** A finger in the middle of the page. */
    fun onTap() {}
    fun onSelection(p: Passage?) {}
    /** A highlight touched. */
    fun onNote(id: String, box: Box?) {}
    fun onPicture(picture: BookResource, alt: String) {}
    /** The words of a call to a note, and where they are in the book. */
    fun onFootnote(text: String, to: Target) {}
    /** A link of the book, before it is followed. */
    fun onLink() {}
    /** An address outside the book: shown before it opens. */
    fun onExternal(url: String) {}
    /** A finger along the edge: so much brighter, or dimmer. */
    fun onBright(by: Float) {}
}

/**
 * An EPUB in its closed page (ADR 0073): this side fetches the chapters, cleaned by the server, and hands them over as
 * messages. The page is the site's own (server/internal/books/frame), carried by the app; it has no network and no way
 * in here but these messages. What comes back is data from a stranger's page: numbers are checked, addresses are shown
 * before they open. Everything here happens on the main thread.
 */
class EpubReader(
    private val content: BookContent,
    private val language: String,
    private val start: Target,
    private val chapters: Chapters,
    scope: CoroutineScope,
    private val listener: EpubListener,
    /** Where a chapter's message is written: its pictures can weigh much. */
    private val work: CoroutineContext = Dispatchers.Default,
) {
    enum class State { Loading, Shown, Failed }

    private val stateNow = MutableStateFlow(State.Loading)
    val state: StateFlow<State> = stateNow.asStateFlow()
    private val shownNow = MutableStateFlow<Shown?>(null)
    val shown: StateFlow<Shown?> = shownNow.asStateFlow()

    // A chapter that fails to load must not end the reader.
    private val scope = CoroutineScope(scope.coroutineContext + SupervisorJob(scope.coroutineContext.job))
    private var post: ((String) -> Unit)? = null
    private var settings: FrameSettings? = null
    private var notes: List<BookNote> = emptyList()
    private var found: List<BookHit> = emptyList()
    private var hit: BookHit? = null
    private var chapter = -1
    private var run = 0
    private var last = start
    private var watch: Job? = null
    private var footnote: Target? = null
    private val kept = LinkedHashMap<Int, Deferred<Ready>>()

    private class Ready(val chapter: BookChapter, val resources: Map<Int, BookResource>)

    val chapterCount: Int get() = content.lengths.size

    /** A page came up (again, when the system ended the one before): [post] sends it text. */
    fun connected(post: (String) -> Unit) {
        this.post = post
        chapter = -1
        expect()
    }

    /** The page is gone; [connected] is called for the next one. */
    fun disconnected() {
        post = null
        watch?.cancel()
        shownNow.value?.let { last = Target(it.place, it.offset) }
    }

    fun configure(s: FrameSettings) {
        settings = s
        say("settings") { put("settings", Wire.encodeToJsonElement(FrameSettings.serializer(), withNext(s))) }
    }

    private fun withNext(s: FrameSettings) = s.copy(hasNext = chapter < chapterCount - 1)

    /** Turns the page. [line]: moves the ruler first, when there is one. */
    fun step(by: Int, line: Boolean = false) = say("step") { put("by", by); put("line", line) }

    fun unselect() = say("unselect") {}

    fun mark(notes: List<BookNote>) {
        this.notes = notes
        paint()
    }

    /** Shows what a search found, and goes to [current]. */
    fun highlight(found: List<BookHit>, current: BookHit?) {
        this.found = found
        hit = current
        if (current != null) go(Target(current.chapter, current.offset))
        if (current == null || current.chapter == chapter) paintFound()
    }

    fun retry() = go(last)

    fun go(to: Target) {
        val n = to.place.coerceIn(0, maxOf(0, chapterCount - 1))
        val mine = ++run
        last = to
        if (n == chapter) {
            say("go") { putJsonObject("at") { at(to) } }
            return
        }
        // A chapter near at hand shows at once: no flicker of a waiting sign.
        val wait = scope.launch {
            delay(200)
            if (run == mine) stateNow.value = State.Loading
        }
        scope.launch {
            try {
                val c = load(n).await()
                if (run != mine) return@launch
                val message = withContext(work) { showing(c, n, to) }
                if (run != mine || post == null) return@launch
                chapter = n
                expect()
                settings?.let { configure(it) }
                post?.invoke(message)
                // The next one is fetched while this one is read.
                if (n + 1 < chapterCount) load(n + 1)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                if (run == mine) stateNow.value = State.Failed
            } finally {
                wait.cancel()
            }
        }
    }

    private fun showing(c: Ready, n: Int, to: Target): String = buildJsonObject {
        put("type", "show")
        putJsonObject("chapter") {
            put("html", c.chapter.html)
            putJsonArray("styles") { c.chapter.styles.forEach { add(it) } }
            put("resources", buildJsonArray {
                for ((id, r) in c.resources) add(buildJsonObject {
                    put("id", id)
                    put("type", r.type)
                    put("b64", Base64.encode(r.bytes))
                })
            })
            put("body_class", c.chapter.body_class)
            put("language", c.chapter.language.ifEmpty { language })
            put("direction", c.chapter.direction.ifEmpty { if (content.rtl) "rtl" else "" })
            put("width", c.chapter.width)
            put("height", c.chapter.height)
            put("fixed", content.fixed)
            put("from", to.turn)
            put("first", n == 0)
            put("last", n == chapterCount - 1)
            putJsonObject("at") { at(to) }
        }
    }.toString()

    private fun JsonObjectBuilder.at(to: Target) {
        put("offset", to.offset)
        to.anchor?.let { put("anchor", it) }
        put("end", to.end)
    }

    private fun load(n: Int): Deferred<Ready> {
        kept[n]?.let { if (!it.isCancelled) return it }
        val job = scope.async {
            val c = chapters.chapter(n)
            Ready(c, c.resources.map { id -> async { id to chapters.resource(id) } }.mapNotNull { a -> a.await().let { (id, r) -> r?.let { id to it } } }.toMap())
        }
        kept[n] = job
        for (old in kept.keys.toList()) {
            if (kept.size <= KEPT) break
            if (old != n && old != chapter) kept.remove(old)
        }
        return job
    }

    private inline fun say(type: String, more: JsonObjectBuilder.() -> Unit) {
        val post = post ?: return
        post(buildJsonObject { put("type", type); more() }.toString())
    }

    // The page owes an answer: without one the reader would stay on « opening » for ever.
    private fun expect() {
        watch?.cancel()
        watch = scope.launch {
            delay(PAGE_WAIT_MS)
            broken()
        }
    }

    private fun broken() {
        watch?.cancel()
        run++
        chapter = -1
        stateNow.value = State.Failed
    }

    private fun paint() = say("marks") {
        put("marks", buildJsonArray {
            for (m in notes) if (m.place == chapter) add(buildJsonObject {
                put("id", m.id); put("offset", m.offset); put("length", m.length); put("color", m.color); put("noted", m.note.isNotEmpty())
            })
        })
    }

    private fun paintFound() = say("highlight") {
        fun one(h: BookHit) = buildJsonObject { put("offset", h.offset); put("length", h.length) }
        put("found", buildJsonArray { found.filter { it.chapter == chapter }.take(200).forEach { add(one(it)) } })
        hit?.takeIf { it.chapter == chapter }?.let { put("current", one(it)) }
    }

    /** What the page says. */
    fun hear(text: String) {
        val d = runCatching { Wire.parseToJsonElement(text).jsonObject }.getOrNull() ?: return
        when (d.text("type")) {
            "ready" -> {
                watch?.cancel()
                chapter = -1
                settings?.let { configure(it) }
                go(last)
            }
            "shown" -> {
                watch?.cancel()
                stateNow.value = State.Shown
                paint()
                if (found.isNotEmpty()) paintFound()
            }
            "failed" -> broken()
            "place" -> {
                if (chapter < 0) return
                val offset = d.int("offset")
                val end = chapter == chapterCount - 1 && d.flag("end")
                shownNow.value = Shown(
                    place = chapter, offset = offset, until = maxOf(offset + 1, d.int("until")),
                    percent = if (end) 1.0 else percentAt(content.lengths, chapter, offset),
                    page = d.int("page"), pages = maxOf(1, d.int("pages")), end = end, text = d.text("text").take(120),
                )
            }
            "edge" -> when {
                chapter < 0 -> Unit
                d.number("by") > 0 -> if (chapter < chapterCount - 1) go(Target(chapter + 1, turn = 1)) else listener.onEnd()
                chapter > 0 -> go(Target(chapter - 1, end = true, turn = -1))
            }
            "link" -> if (d.int("chapter") < chapterCount) {
                listener.onLink()
                go(Target(d.int("chapter"), anchor = d.text("anchor")))
            }
            "note" -> {
                val to = Target(d.int("chapter"), anchor = d.text("anchor"))
                if (to.place >= chapterCount) return
                footnote = to
                scope.launch {
                    val html = try {
                        load(to.place).await().chapter.html
                    } catch (e: CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        ""
                    }
                    // The page reads the words out of it: it is made for that, this side has no HTML.
                    say("footnote") { put("html", html); put("anchor", to.anchor.orEmpty()) }
                }
            }
            "footnote" -> {
                val to = footnote ?: return
                footnote = null
                val words = d.text("text").take(2500)
                if (words.isNotEmpty()) listener.onFootnote(words, to)
                else {
                    listener.onLink()
                    go(to)
                }
            }
            "selection" -> listener.onSelection(if (d.int("length") > 0) Passage(d.int("offset"), d.int("length"), d.text("text").take(4000), d.box()) else null)
            "mark" -> d.text("id").takeIf { id -> notes.any { it.id == id } }?.let { listener.onNote(it, d.box()) }
            "bright" -> listener.onBright(d.number("by").coerceIn(-1.0, 1.0).toFloat())
            "picture" -> {
                val id = d.int("id")
                val from = kept[chapter] ?: return
                scope.launch { runCatching { from.await() }.getOrNull()?.resources?.get(id)?.let { listener.onPicture(it, d.text("alt").take(500)) } }
            }
            "external" -> d.text("url").takeIf { it.startsWith("https://") || it.startsWith("http://") || it.startsWith("mailto:") }?.let { listener.onExternal(it.take(4000)) }
            "tap" -> listener.onTap()
        }
    }

    private fun JsonObject.value(k: String): JsonPrimitive? = get(k) as? JsonPrimitive
    private fun JsonObject.text(k: String): String = value(k)?.takeIf { it.isString }?.contentOrNull.orEmpty()
    private fun JsonObject.number(k: String): Double = value(k)?.doubleOrNull?.takeIf { it.isFinite() } ?: 0.0
    private fun JsonObject.int(k: String): Int = number(k).coerceIn(0.0, Int.MAX_VALUE / 2.0).toInt()
    private fun JsonObject.flag(k: String): Boolean = value(k)?.booleanOrNull == true
    private fun JsonObject.box(): Box? = (get("box") as? JsonObject)?.let { b ->
        Box(b.number("left").toFloat(), b.number("top").toFloat(), maxOf(0.0, b.number("width")).toFloat(), maxOf(0.0, b.number("height")).toFloat())
    }

    companion object {
        private const val KEPT = 4
        const val PAGE_WAIT_MS = 20_000L
    }
}
