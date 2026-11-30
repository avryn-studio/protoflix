package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class DownloadSourceTest {
    @Test
    fun aLinkOrAMagnetIsWhatTheServerTakes() {
        assertEquals(DownloadSource(kind = "url", url = "https://example.com/film.mkv"), downloadSource(" https://example.com/film.mkv "))
        assertEquals(DownloadSource(kind = "magnet", uri = "magnet:?xt=urn:btih:abc"), downloadSource("magnet:?xt=urn:btih:abc"))
        assertEquals("url", downloadSource("HTTP://box/a.mp4")?.kind)
        assertNull(downloadSource("ftp://box/a.mp4"))
        assertNull(downloadSource("un film"))
    }
}
