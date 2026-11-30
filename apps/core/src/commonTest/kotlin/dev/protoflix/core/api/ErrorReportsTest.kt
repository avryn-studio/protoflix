package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ErrorReportsTest {
    private val body = """
        {"mode":"ask","sending":"send","pending":[
          {"id":"a1","component":"playback","message":"conversion failed","count":2,"last_seen":"2026-11-28T10:00:00Z",
           "report":{"schema":1,"fingerprint":"a1","message":"conversion failed","count":2}},
          {"id":"b2","message":"boom","report":{"schema":1,"fingerprint":"b2"}}]}
    """.trimIndent()

    @Test
    fun readsWhatTheServerSays() {
        val r = Wire.decodeFromString(ErrorReports.serializer(), body)
        assertTrue(r.canSend)
        assertEquals(listOf("b2"), r.toAsk(setOf("a1")).map { it.id })
        assertEquals(emptyList(), r.copy(mode = "never").toAsk(emptySet()))
    }

    @Test
    fun copiesTheReportExactly() {
        val r = Wire.decodeFromString(ErrorReports.serializer(), body)
        val one = reportText(r.pending.take(1))
        assertEquals(r.pending[0].report, Wire.parseToJsonElement(one))
        assertTrue(reportText(r.pending).trimStart().startsWith("["))
    }
}
