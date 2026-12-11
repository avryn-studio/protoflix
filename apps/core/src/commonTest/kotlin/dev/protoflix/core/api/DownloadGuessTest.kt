package dev.protoflix.core.api

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DownloadGuessTest {
    private fun read(json: String) = Wire.decodeFromString(Download.serializer(), json)

    @Test
    fun whatTheNameSaysShowsUntilTheFileIsFiled() {
        val d = read(
            """{"id":"dl_1","name":"Big.Buck.Bunny.2008.mkv","state":"downloading","guess":{"kind":"movie","source":"tmdb","title":"Big Buck Bunny","year":2008,
            |"image":"/api/v1/downloads/dl_1/image","backdrop":"/api/v1/downloads/dl_1/image?kind=backdrop"}}""".trimMargin(),
        )
        assertEquals("Big Buck Bunny", d.workTitle)
        assertEquals("/api/v1/downloads/dl_1/image?kind=backdrop", d.picture)
        val filed = read("""{"id":"dl_1","state":"completed","work":{"item_id":"itm_1","kind":"movie","title":"Big Buck Bunny (2008)","image":"/api/v1/artwork/art_1"},
            |"guess":{"kind":"movie","title":"Big Buck Bunny","image":"/api/v1/downloads/dl_1/image"}}""".trimMargin())
        assertEquals("Big Buck Bunny (2008)", filed.workTitle)
        assertEquals("/api/v1/artwork/art_1", filed.picture)
        val gone = read("""{"id":"dl_1","state":"completed","work":{"item_id":"itm_1","title":"X","image":"/api/v1/artwork/art_1","gone":true}}""")
        assertNull(gone.picture)
        assertNull(gone.workTitle)
    }

    @Test
    fun theQuestionsAreSaid() {
        val d = read("""{"id":"dl_2","state":"paused","error":{"code":"needs_album","message":"Quel album ?"},"album_hint":{"artist":"Niska","album":"Lova"}}""")
        assertTrue(d.needsAlbum)
        assertFalse(d.needsChoice)
        assertEquals(AlbumHint("Niska", "Lova"), d.album_hint)
        assertTrue(read("""{"id":"dl_3","state":"paused","error":{"code":"needs_choice"}}""").needsChoice)
    }

    @Test
    fun theAnswerIsTheClassifyAction() {
        val film = Json.parseToJsonElement(Wire.encodeToString(DownloadClassify.serializer(), DownloadClassify(kind = "movie", tmdb = "10378"))).jsonObject
        assertEquals("classify", film["action"]?.jsonPrimitive?.content)
        assertEquals("movie", film["kind"]?.jsonPrimitive?.content)
        assertEquals("10378", film["tmdb"]?.jsonPrimitive?.content)
        assertNull(film["album"])
        val album = Json.parseToJsonElement(Wire.encodeToString(DownloadClassify.serializer(), DownloadClassify(kind = "music", artist = "", album = "Lova"))).jsonObject
        assertEquals("music", album["kind"]?.jsonPrimitive?.content)
        assertEquals("Lova", album["album"]?.jsonPrimitive?.content)
    }
}
