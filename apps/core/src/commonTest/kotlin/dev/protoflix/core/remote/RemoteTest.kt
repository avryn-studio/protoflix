package dev.protoflix.core.remote

import dev.protoflix.core.api.ServerEvent
import dev.protoflix.core.api.Wire
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class RemoteTest {
    @Test
    fun readsTheServersEvents() {
        val cmd = readRemoteEvent(ServerEvent("7", "remote.command",
            """{"id":"AB","at":"2026-11-10T10:00:00Z","from":{"account_name":"Léa","device_name":"Pixel 9 Pro"},"type":"seek","delta_ms":10000}"""))
        assertIs<RemoteEvent.Command>(cmd)
        assertEquals(10_000L, cmd.command.delta_ms)
        assertEquals("Léa · Pixel 9 Pro", cmd.command.from.label)

        val state = readRemoteEvent(ServerEvent("8", "remote.state",
            """{"device_id":"dev_1","name":"Salon","allowed":true,"state":{"screen":"player","playing":true,"position_ms":1000,"duration_ms":5000,"novelty":1}}"""))
        assertIs<RemoteEvent.State>(state)
        assertTrue(state.target.state!!.playingSomething)

        assertNull(readRemoteEvent(ServerEvent("9", "jobs.updated", "{}")))
        assertNull(readRemoteEvent(ServerEvent("9", "remote.command", "{broken")))
    }

    @Test
    fun extrapolatesThePosition() {
        val s = RemoteState(screen = "player", playing = true, position_ms = 1_000, duration_ms = 5_000)
        assertEquals(3_000, s.positionAfter(2_000))
        assertEquals(5_000, s.positionAfter(60_000))
        assertEquals(1_000, s.copy(playing = false).positionAfter(2_000))
    }

    @Test
    fun commandsCarryOnlyTheirFields() {
        val json = Wire.encodeToString(RemoteCommand.serializer(), RemoteCommand.seekBy(-10_000))
        assertEquals("""{"type":"seek","delta_ms":-10000}""", json)
    }
}
