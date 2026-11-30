package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals

class SseTest {
    @Test
    fun messagesAreCutAtBlankLinesWhateverTheReads() {
        val text = ": ping\n\nid: 7\nevent: jobs.updated\ndata: {\"id\":\"job_é\"}\n\nid: 8\r\nevent: sessions.ended\r\ndata: {}\r\n\r\n"
        val bytes = text.encodeToByteArray()
        val p = SseParser()
        val got = mutableListOf<ServerEvent>()
        // Three bytes at a time, as a slow network gives them: "é" is cut in two.
        var i = 0
        while (i < bytes.size) {
            val n = minOf(3, bytes.size - i)
            got += p.feed(bytes.copyOfRange(i, i + n), n)
            i += n
        }
        assertEquals(listOf(ServerEvent("7", "jobs.updated", "{\"id\":\"job_é\"}"), ServerEvent("8", "sessions.ended", "{}")), got)
    }
}
