package dev.protoflix.core.books

import dev.protoflix.core.api.BookChapter
import dev.protoflix.core.api.BookContent
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.BookResource
import dev.protoflix.core.api.Wire
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancel
import kotlinx.coroutines.Job
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.coroutines.EmptyCoroutineContext
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class EpubReaderTest {
    private val asked = mutableListOf<Int>()
    private var broken = false
    private val events = mutableListOf<String>()
    private val chapters = object : Chapters {
        override suspend fun chapter(n: Int): BookChapter {
            asked += n
            if (broken) error("no network")
            return BookChapter("<p>chapitre $n</p>", resources = if (n == 0) listOf(7, 8) else emptyList(), length = 1000)
        }
        override suspend fun resource(id: Int) = if (id == 7) BookResource("image/png", byteArrayOf(1, 2, 3)) else null
    }
    private val listener = object : EpubListener {
        override fun onEnd() { events += "end" }
        override fun onExternal(url: String) { events += url }
        override fun onFootnote(text: String, to: Target) { events += "note:$text:${to.place}" }
        override fun onNote(id: String, box: Box?) { events += "mark:$id" }
    }
    private val said = mutableListOf<JsonObject>()
    private fun last(type: String) = said.last { it["type"]!!.jsonPrimitive.content == type }

    private fun TestScope.settle() = runCurrent()

    private fun test(start: Target = Target(1, 30), f: suspend TestScope.(EpubReader) -> Unit) = runTest {
        val scope = CoroutineScope(coroutineContext + Job(coroutineContext[Job]))
        val r = EpubReader(BookContent("epub", 3, listOf(1000, 1000, 1000)), "fr", start, chapters, scope, listener, EmptyCoroutineContext)
        r.configure(frameSettings(Look(), 400, Screen.Phone, "Suite", true))
        r.connected { said += Wire.parseToJsonElement(it).jsonObject }
        r.hear("""{"type":"ready"}""")
        settle()
        f(r)
        scope.cancel()
    }

    @Test
    fun it_opens_at_the_place_and_says_where_one_is() = test { r ->
        val c = last("show")["chapter"]!!.jsonObject
        assertEquals("30", c["at"]!!.jsonObject["offset"]!!.jsonPrimitive.content)
        assertEquals("fr", c["language"]!!.jsonPrimitive.content)
        assertEquals("settings", said.first()["type"]!!.jsonPrimitive.content)
        r.hear("""{"type":"shown"}""")
        r.hear("""{"type":"place","offset":500,"page":2,"pages":4,"until":700,"end":true,"text":"mots"}""")
        assertEquals(EpubReader.State.Shown, r.state.value)
        assertEquals(Shown(1, 500, 700, 0.5, 2, 4, false, "mots"), r.shown.value)
        assertTrue(2 in asked, "the next chapter is fetched ahead")
    }

    @Test
    fun past_the_last_page_comes_the_next_chapter_then_the_end() = test { r ->
        r.hear("""{"type":"edge","by":1}"""); settle()
        val c = last("show")["chapter"]!!.jsonObject
        assertEquals("true", c["last"]!!.jsonPrimitive.content)
        assertEquals("1", c["from"]!!.jsonPrimitive.content)
        r.hear("""{"type":"place","offset":990,"end":true}""")
        assertEquals(1.0, r.shown.value!!.percent)
        r.hear("""{"type":"edge","by":1}""")
        assertEquals(listOf("end"), events)
        r.hear("""{"type":"edge","by":-1}"""); settle()
        assertEquals("true", last("show")["chapter"]!!.jsonObject["at"]!!.jsonObject["end"]!!.jsonPrimitive.content)
    }

    @Test
    fun pictures_go_as_text_and_a_missing_one_leaves_its_place() = test(Target(0)) { _ ->
        val r = last("show")["chapter"]!!.jsonObject["resources"]!!.jsonArray
        assertEquals(1, r.size)
        assertEquals("AQID", r[0].jsonObject["b64"]!!.jsonPrimitive.content)
    }

    @Test
    fun what_a_strange_page_says_is_checked() = test { r ->
        for (bad in listOf("nonsense", "[]", "{}", """{"type":"place","offset":"x","page":-4,"pages":1e99}""", """{"type":"external","url":"file:///etc/passwd"}""", """{"type":"external","url":"javascript:alert(1)"}""", """{"type":"link","chapter":99}""", """{"type":"mark","id":"unknown"}""")) r.hear(bad)
        assertTrue(events.isEmpty())
        assertEquals(0, r.shown.value!!.offset)
        r.hear("""{"type":"external","url":"https://example.org/"}""")
        assertEquals(listOf("https://example.org/"), events)
    }

    @Test
    fun a_call_to_a_note_shows_its_words() = test { r ->
        r.hear("""{"type":"note","chapter":2,"anchor":"n1"}"""); settle()
        assertEquals("<p>chapitre 2</p>", last("footnote")["html"]!!.jsonPrimitive.content)
        r.hear("""{"type":"footnote","text":"Voir plus loin."}""")
        assertEquals(listOf("note:Voir plus loin.:2"), events)
    }

    @Test
    fun highlights_are_those_of_the_chapter_shown() = test { r ->
        r.mark(listOf(BookNote("a", place = 1, offset = 3, length = 4), BookNote("b", place = 2)))
        assertEquals(listOf("a"), last("marks")["marks"]!!.jsonArray.map { it.jsonObject["id"]!!.jsonPrimitive.content })
        r.hear("""{"type":"mark","id":"a"}""")
        assertEquals(listOf("mark:a"), events)
    }

    @Test
    fun a_chapter_that_does_not_come_says_so_and_is_asked_again() = test { r ->
        broken = true
        r.hear("""{"type":"edge","by":-1}"""); settle()
        assertEquals(EpubReader.State.Failed, r.state.value)
        broken = false
        r.retry(); settle()
        r.hear("""{"type":"shown"}""")
        assertEquals(EpubReader.State.Shown, r.state.value)
    }

    @Test
    fun a_page_that_never_answers_is_not_waited_for_ever() = test { r ->
        advanceTimeBy(EpubReader.PAGE_WAIT_MS + 1)
        assertEquals(EpubReader.State.Failed, r.state.value)
    }

    @Test
    fun a_page_taken_by_the_system_comes_back_where_it_was() = test { r ->
        r.hear("""{"type":"shown"}""")
        r.hear("""{"type":"place","offset":640,"until":700}""")
        r.disconnected()
        assertNull(said.lastOrNull { it["type"]!!.jsonPrimitive.content == "go" })
        r.connected { said += Wire.parseToJsonElement(it).jsonObject }
        r.hear("""{"type":"ready"}"""); settle()
        assertEquals("640", last("show")["chapter"]!!.jsonObject["at"]!!.jsonObject["offset"]!!.jsonPrimitive.content)
    }
}
