package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals

class LyricsTest {
    @Test
    fun theLineSungIsTheLastReached() {
        val l = Wire.decodeFromString(Lyrics.serializer(),
            """{"synced":true,"lines":[{"at_ms":1000,"text":"un"},{"at_ms":4000,"text":""},{"at_ms":5000,"text":"deux"}],"source":"lrc"}""")
        assertEquals(-1, l.lineAt(500))
        assertEquals(0, l.lineAt(1000))
        assertEquals(1, l.lineAt(4500))
        assertEquals(2, l.lineAt(90_000))
        assertEquals(-1, l.copy(synced = false).lineAt(90_000))
    }
}
