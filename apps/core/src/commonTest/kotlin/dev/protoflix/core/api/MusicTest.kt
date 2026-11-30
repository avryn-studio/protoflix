package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals

class MusicTest {
    @Test
    fun losslessSaysDepthAndRateOthersTheirCodec() {
        assertEquals("FLAC · 24 bits / 96 kHz", AudioFormat("flac", bit_depth = 24, sample_rate = 96000, lossless = true, hi_res = true).label())
        assertEquals("FLAC · 16 bits / 44.1 kHz", AudioFormat("flac", bit_depth = 16, sample_rate = 44100, lossless = true).label())
        assertEquals("FLAC · 16 bits / 44,1 kHz", AudioFormat("flac", bit_depth = 16, sample_rate = 44100, lossless = true).label(decimal = ','))
        assertEquals("FLAC · 24 bits / 88,2 kHz", AudioFormat("flac", bit_depth = 24, sample_rate = 88200, lossless = true).label(decimal = ','))
        assertEquals("FLAC · 24 bits / 22.1 kHz", AudioFormat("flac", bit_depth = 24, sample_rate = 22050, lossless = true).label())
        assertEquals("MP3", AudioFormat("mp3", sample_rate = 44100).label())
        assertEquals("ALAC", AudioFormat("alac", lossless = true).label())
    }

    @Test
    fun playlistPlaysLikeAnAlbumEachTrackSayingWhereFrom() {
        val p = Playlist(
            id = "p", name = "Soir", track_count = 2,
            entries = listOf(
                PlaylistEntry("e1", MusicTrack(id = "t1", title = "Un", artist = "A"), album_title = "Premier"),
                PlaylistEntry("e2", MusicTrack(id = "t2", title = "Deux", artist = "B"), album_title = "Second"),
            ),
        )
        val a = p.asAlbum()
        assertEquals("Soir", a.title)
        assertEquals(listOf("t1", "t2"), a.tracks.map { it.id })
        assertEquals(listOf("Premier", "Second"), a.tracks.map { it.album_title })
        assertEquals(true, a.compilation)
    }

    @Test
    fun musicSearchReadsArtistsAlbumsAndTracks() {
        val found = Wire.decodeFromString(
            MusicSearch.serializer(),
            """{"artists":[{"id":"art_1","name":"Air","album_count":3}],
               "albums":[{"id":"alb_1","title":"Moon Safari","artist":{"id":"art_1","name":"Air"},"genres":[],"compilation":false,"track_count":10,"duration_ms":2600000,"cover_url":"/c","added_at":"2026-01-01T00:00:00Z"}],
               "tracks":[{"id":"trk_1","album_id":"alb_1","title":"La femme d'argent","artist":"Air","disc":1,"number":1,"duration_ms":431000,"available":true,"album_title":"Moon Safari","cover_url":"/c","extra":"ignored"}]}""",
        )
        assertEquals(false, found.isEmpty)
        assertEquals("Moon Safari", found.tracks.single().album_title)
        assertEquals("/c", found.tracks.single().cover_url)
        assertEquals(true, MusicSearch().isEmpty)
    }

    @Test
    fun discIsSaidOnlyWhenThereAreSeveral() {
        val t = MusicTrack(id = "t", title = "Intro", disc = 2, number = 3)
        assertEquals("3. Intro", trackLabel(t, discs = 1))
        assertEquals("2.3. Intro", trackLabel(t, discs = 2))
        assertEquals("Intro", trackLabel(t.copy(number = 0), discs = 1))
    }
}
