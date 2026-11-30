package dev.protoflix.core.playback

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PrefetchTest {
    private val base = "http://192.168.1.20:8096/media/s/tok/sess/main.m3u8?v=2"

    @Test
    fun entriesResolveAsThePlayerResolvesThem() {
        assertEquals("http://192.168.1.20:8096/media/s/tok/sess/seg_00001.m4s", Prefetch.resolve(base, "seg_00001.m4s"))
        assertEquals("http://192.168.1.20:8096/other/init.mp4", Prefetch.resolve(base, "/other/init.mp4"))
        assertEquals("https://cdn.example/x.ts", Prefetch.resolve(base, "https://cdn.example/x.ts"))
    }

    @Test
    fun aPlaylistAsFarAsItIsWritten() {
        val text = """
            #EXTM3U
            #EXT-X-VERSION:7
            #EXT-X-TARGETDURATION:2
            #EXT-X-MAP:URI="init.mp4"
            #EXTINF:1.000,
            seg_00000.m4s
            #EXTINF:2.002,
            seg_00001.m4s
        """.trimIndent()
        val p = Prefetch.parsePlaylist(text, base)
        assertEquals("http://192.168.1.20:8096/media/s/tok/sess/init.mp4", p.init)
        assertEquals(listOf(1.0, 2.002), p.segments.map { it.seconds })
        assertEquals("http://192.168.1.20:8096/media/s/tok/sess/seg_00001.m4s", p.segments[1].url)
        assertFalse(p.complete)
        assertTrue(Prefetch.parsePlaylist("$text\n#EXT-X-ENDLIST", base).complete)
    }

    @Test
    fun whatIsHeldIsHandedOverOnce() {
        assertNull(Prefetch.claim("http://nowhere/x"))
    }
}
