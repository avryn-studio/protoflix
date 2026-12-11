package dev.protoflix.wear

import dev.protoflix.core.remote.RemoteTarget
import org.junit.Assert.assertEquals
import org.junit.Test

class RemoteTest {
    private fun tv(id: String, name: String, same: Boolean = true, allowed: Boolean = true, gone: Boolean = false) =
        RemoteTarget(id, name, same_account = same, allowed = allowed, gone = gone)

    @Test
    fun onlyTheTvsThisAccountMayDriveShowTheirOwnFirst() {
        val list = drivable(listOf(tv("1", "Salon", same = false), tv("2", "chambre"), tv("3", "Bureau", allowed = false), tv("4", "Cuisine", gone = true), tv("5", "Atelier")))
        assertEquals(listOf("5", "2", "1"), list.map { it.device_id })
    }

    @Test
    fun aTvHeardReplacesItselfOrLeaves() {
        val start = listOf(tv("1", "Salon"), tv("2", "Chambre"))
        assertEquals(listOf("Salon", "Chambre 2"), merged(start, tv("2", "Chambre 2")).map { it.name }.sorted().reversed())
        assertEquals(listOf("2"), merged(start, tv("1", "Salon", gone = true)).map { it.device_id })
        assertEquals(3, merged(start, tv("3", "Bureau")).size)
    }

    @Test
    fun aPositionReadsAsOnThePlayer() {
        assertEquals("0:00", clock(0))
        assertEquals("4:05", clock(245_000))
        assertEquals("1:02:03", clock(3_723_999))
        assertEquals("0:00", clock(-5))
    }

    @Test
    fun theCodeReadsInTwoHalves() {
        assertEquals("7DPT-2WEE", spaced("7DPT-2WEE"))
        assertEquals("7DPT 2WEE", spaced("7DPT2WEE"))
        assertEquals("AB12", spaced("AB12"))
    }

    @Test
    fun theCrownCountsWholeStepsAndKeepsTheRest() {
        val crown = Crown(pixelsPerStep = 50f)
        assertEquals(0, crown.turn(30f))
        assertEquals(1, crown.turn(30f)) // 60: one step, 10 kept
        assertEquals(2, crown.turn(95f)) // 105
        assertEquals(-1, crown.turn(-60f)) // 5 - 60 = -55
        assertEquals(0, crown.turn(-40f)) // -5 - 40 = -45
    }
}
