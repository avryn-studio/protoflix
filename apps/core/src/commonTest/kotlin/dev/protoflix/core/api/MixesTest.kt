package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals

class MixesTest {
    @Test
    fun aMixCarriesItsArtistAndCover() {
        val m = Wire.decodeFromString(DailyMix.serializer(),
            """{"n":2,"artist":{"id":"ar1","name":"Nina Simone"},"album":{"id":"al1","title":"Pastel Blues","cover_url":"/c.jpg","extra":1}}""")
        assertEquals(2, m.n)
        assertEquals("ar1", m.artist.id)
        assertEquals("Pastel Blues", m.album.title)
    }
}
