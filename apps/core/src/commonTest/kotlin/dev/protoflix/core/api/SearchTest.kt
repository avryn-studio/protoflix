package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class SearchTest {
    /** /search as the server sends it: people, sagas and genres on the first page, absent when none. */
    @Test
    fun sagasAndGenresAreRead() {
        val r = Wire.decodeFromString(
            SearchResults.serializer(),
            """{"items":[{"id":"itm_1","kind":"movie","title":"Dune"}],"next_cursor":"c1",
               "people":[{"id":"per_1","name":"Scarlett Johansson","photo_url":null}],
               "sagas":[{"id":"col_1","name":"Dune","poster_url":"/p.jpg","backdrop_url":null,"item_count":2}],
               "genres":[{"name":"Science-Fiction","movies":12,"series":3}]}""",
        )
        assertEquals("itm_1", r.items.single().id)
        assertEquals("Scarlett Johansson", r.people.single().name)
        assertEquals(2, r.sagas.single().item_count)
        assertEquals(GenreHit("Science-Fiction", 12, 3), r.genres.single())
        val later = Wire.decodeFromString(SearchResults.serializer(), """{"items":[],"next_cursor":null}""")
        assertTrue(later.people.isEmpty() && later.sagas.isEmpty() && later.genres.isEmpty())
    }
}
