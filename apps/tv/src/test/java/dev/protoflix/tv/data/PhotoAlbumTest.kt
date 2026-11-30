package dev.protoflix.tv.data

import dev.protoflix.core.api.Photo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.LocalDateTime
import java.time.YearMonth

class PhotoAlbumTest {
    private fun p(id: String, taken: String?, sent: String = "2026-01-01T10:00:00Z") = Photo(id = id, taken_at = taken, created_at = sent, thumbnail_url = "/api/v1/me/library/photos/$id/thumbnail")

    @Test
    fun `a photo is dated by the camera, else by its sending`() {
        assertEquals(LocalDateTime.of(2024, 7, 14, 15, 30), p("a", "2024-07-14T15:30:00").moment)
        assertEquals(YearMonth.of(2026, 1), p("b", null).month)
        assertNull(p("c", "not a date", sent = "neither").moment)
    }

    @Test
    fun `months follow the server's order, each once`() {
        val photos = listOf(
            p("1", "2024-08-02T10:00:00"), p("2", "2024-08-01T10:00:00"),
            p("3", "2024-07-30T10:00:00"),
            p("4", null, sent = "bad"), p("5", null, sent = "bad"),
        )
        assertEquals(
            listOf(YearMonth.of(2024, 8) to 0..1, YearMonth.of(2024, 7) to 2..2, null to 3..4),
            monthsOf(photos),
        )
        assertEquals(emptyList<Pair<YearMonth?, IntRange>>(), monthsOf(emptyList()))
    }

    @Test
    fun `the thumbnail asks for one of the server's two widths`() {
        assertEquals("/api/v1/me/library/photos/a/thumbnail?width=1280", p("a", null).thumbnail(1280))
        assertEquals("/x?t=1&width=320", Photo(id = "x", thumbnail_url = "/x?t=1").thumbnail(320))
    }

    @Test
    fun `another account starts from an empty album`() {
        val album = PhotoAlbum.of("first")
        album.photos.add(p("a", null))
        assertEquals(1, PhotoAlbum.of("first").photos.size)
        assertEquals(0, PhotoAlbum.of("second").photos.size)
    }
}
