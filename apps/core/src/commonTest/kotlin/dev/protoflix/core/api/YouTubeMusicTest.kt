package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class YouTubeMusicTest {
    @Test
    fun readsAPageAsTheServerSendsIt() {
        val p = Wire.decodeFromString(
            YtPage.serializer(),
            """{"kind":"album","id":"MPREb_x","title":"Whenever You Need Somebody","artist":"Rick Astley","year":"1987",
               "link":"https://music.youtube.com/browse/MPREb_x","tracks":[{"kind":"track","id":"dQw4w9WgXcQ","title":"Never Gonna Give You Up","seconds":213}],
               "extra":1}""",
        )
        assertEquals("album", p.item.kind)
        assertEquals(213, p.tracks.single().seconds)
        assertTrue(p.shelves.isEmpty())
    }

    @Test
    fun findsTheTrackASongBecame() {
        fun t(title: String) = MusicTrack(id = title, title = title)
        val a = Album(id = "a", tracks = listOf(t("Intro"), t("Never Gonna Give You Up"), t("Whenever You Need Somebody")))
        assertEquals(1, ytTrackIndex(a, "never gonna give you up"))
        assertEquals(2, ytTrackIndex(a, "Whenever You Need Somebody (Remastered)"))
        assertEquals(0, ytTrackIndex(a, "Something else"))
    }

    @Test
    fun hidesTheSectionWhenTheModuleOrTheRightIsMissing() {
        assertTrue(ytHidden(ApiError(409, "ytmusic_unavailable")))
        assertTrue(ytHidden(ApiError(403, "forbidden")))
        assertFalse(ytHidden(ApiError(502, "ytmusic_failed")))
    }
}
