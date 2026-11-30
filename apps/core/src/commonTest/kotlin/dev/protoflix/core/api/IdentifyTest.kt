package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class IdentifyTest {
    @Test
    fun aTmdbIdComesFromTheIdOrItsAddress() {
        assertEquals("603", tmdbId(" 603 "))
        assertEquals("1399", tmdbId("https://www.themoviedb.org/tv/1399-game-of-thrones"))
        assertEquals("27205", tmdbId("https://www.themoviedb.org/fr-FR/movie/27205"))
        assertNull(tmdbId("Inception"))
        assertNull(tmdbId("https://example.org/movie/12"))
        assertNull(tmdbId(""))
    }

    @Test
    fun theQueueReadsAsTheServerWritesIt() {
        val text = """{"item":{"id":"i1","kind":"movie","title":"Nowhere","year":2019},
            "candidates":[{"provider":"tmdb","external_id":"42","title":"Nowhere","year":null,"score":0.61,"poster_url":"/api/v1/admin/metadata/image?p=x"}]}"""
        val e = Wire.decodeFromString(ReviewEntry.serializer(), text)
        assertEquals("i1", e.item.id)
        assertEquals("42", e.candidates.single().external_id)
        assertNull(e.candidates.single().year)
    }
}
