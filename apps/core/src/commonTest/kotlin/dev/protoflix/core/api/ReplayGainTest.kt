package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ReplayGainTest {
    @Test
    fun aGainLowersTheVolumeNeverRaisesIt() {
        assertEquals(1f, gainFactor(null))
        assertEquals(0.501f, gainFactor(-6.0), 0.001f)
        assertEquals(1f, gainFactor(4.0))
        assertEquals(1f, gainFactor(Double.NaN))
    }

    /** Within its album the album's gain, elsewhere the song's; each stands in for the other when alone. */
    @Test
    fun albumOrTrack() {
        val g = ReplayGain(track_db = -8.0, album_db = -5.0)
        assertEquals(-5.0, g.db(inAlbum = true))
        assertEquals(-8.0, g.db(inAlbum = false))
        assertEquals(-8.0, ReplayGain(track_db = -8.0).db(inAlbum = true))
        assertEquals(-5.0, ReplayGain(album_db = -5.0).db(inAlbum = false))
        assertNull(ReplayGain().db(true))
        val q = Wire.decodeFromString(PlayQueueItem.serializer(), """{"id":"1","replaygain":{"track_db":-3.5}}""")
        assertEquals(-3.5, q.replaygain?.track_db)
    }
}
