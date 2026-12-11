package dev.protoflix.mobile.android

import dev.protoflix.core.api.Album
import dev.protoflix.core.api.MusicArtist
import dev.protoflix.core.api.MusicSearch
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.mobile.android.MusicLibrary.Companion.Pick
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MusicLibraryTest {
    @Test
    fun idsNameAnAlbumAPlaylistOrOneOfTheirTracks() {
        assertEquals(Pick("alb_1", false), MusicLibrary.parse("album:alb_1"))
        assertEquals(Pick("pl_1", true), MusicLibrary.parse("playlist:pl_1"))
        assertEquals(Pick("alb_1", false, index = 3), MusicLibrary.parse("album:alb_1#3"))
        assertEquals(Pick("alb_1", false, trackId = "trk_9"), MusicLibrary.parse("album:alb_1@trk_9"))
    }

    @Test
    fun otherIdsAreRefused() {
        for (id in listOf("", "recent", "artist:a", "album:", "album:#2", "album:a#x", "album:a@", "playlist:p@trk", "https://x/a.mp3")) {
            assertNull(id, MusicLibrary.parse(id))
        }
    }

    @Test
    fun aTrackFoundBySearchIsFoundAgainInItsAlbum() {
        val a = Album("alb_1", tracks = listOf(MusicTrack("t1"), MusicTrack("t2"), MusicTrack("t3")))
        assertEquals(2, Pick("alb_1", false, trackId = "t3").indexIn(a))
        assertNull(Pick("alb_1", false, trackId = "gone").indexIn(a))
        assertEquals(1, Pick("alb_1", false, index = 1).indexIn(a))
        assertEquals(0, Pick("alb_1", false).indexIn(a))
    }

    private val found = MusicSearch(
        artists = listOf(MusicArtist("art_q", "Queen")),
        albums = listOf(MusicAlbum("alb_ao", "A Night at the Opera"), MusicAlbum("alb_q", "Queen")),
        tracks = listOf(MusicTrack("trk_b", album_id = "alb_ao", title = "Bohemian Rhapsody"), MusicTrack("trk_l", album_id = "alb_ao", title = "Love of My Life")),
    )

    private fun MusicAlbum(id: String, title: String) = Album(id, title)

    @Test
    fun spokenWordsPlayWhatTheyNameExactly() {
        assertEquals("album:alb_ao", MusicLibrary.bestMatch("a night at the opera", found))
        // An album of that very name comes before the artist.
        assertEquals("album:alb_q", MusicLibrary.bestMatch("Queen", found))
        assertEquals("artist:art_q", MusicLibrary.bestMatch("Queen", found.copy(albums = found.albums.take(1))))
        assertEquals("album:alb_ao@trk_l", MusicLibrary.bestMatch(" Love of my life ", found))
    }

    @Test
    fun otherwiseTheFirstTrackThenAlbumThenArtist() {
        assertEquals("album:alb_ao@trk_b", MusicLibrary.bestMatch("rhapsody", found))
        assertEquals("album:alb_ao", MusicLibrary.bestMatch("opera", found.copy(tracks = emptyList())))
        assertEquals("artist:art_q", MusicLibrary.bestMatch("que", MusicSearch(artists = found.artists)))
        assertNull(MusicLibrary.bestMatch("nothing", MusicSearch()))
    }

    @Test
    fun coversAreOnlyTheServersOwnPaths() {
        assertTrue(CoverProvider.safePath("/api/v1/music/albums/alb_1/cover"))
        assertTrue(CoverProvider.safePath("/api/v1/images/x.jpg?v=2"))
        for (p in listOf("", "cover", "//evil.example/a.jpg", "/../../etc/passwd", "/a/..", "https://i.ytimg.com/a.jpg", "/x@evil/a", "/a b", "/a\\b")) {
            assertFalse(p, CoverProvider.safePath(p))
        }
    }
}
