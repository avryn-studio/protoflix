package dev.protoflix.mobile.remote

import androidx.compose.ui.unit.dp
import dev.protoflix.core.remote.RemoteCommand
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The remote's keys: where the thumb lands, and in what order they leave. */
@OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
class RemotePadTest {
    @Test
    fun theRingIsCutInFour() {
        assertEquals("ok", padKey(150f, 150f, 300f))
        assertEquals("up", padKey(150f, 20f, 300f))
        assertEquals("down", padKey(150f, 280f, 300f))
        assertEquals("left", padKey(20f, 150f, 300f))
        assertEquals("right", padKey(280f, 150f, 300f))
        assertEquals("right", padKey(250f, 200f, 300f), "between two arrows, the nearer one")
        assertNull(padKey(5f, 5f, 300f), "the corner is not the pad")
    }

    @Test
    fun thePadFitsSmallAndLargePhones() {
        // 360 x 740 less its system bars: the pad, the two rows and what plays, without scrolling.
        val pad = padSize(692.dp, header = true)
        assertTrue(pad in 250.dp..288.dp, "$pad")
        assertTrue(padSize(600.dp, header = true) >= 200.dp)
        assertEquals(168.dp, padSize(400.dp, header = true))
        assertTrue(padSize(320.dp, header = false) >= 168.dp)
    }

    @Test
    fun keysLeaveInOrderAndAHeldKeyNeverRunsOn() = runTest {
        val q = KeyQueue()
        val sent = mutableListOf<String?>()
        val gate = CompletableDeferred<Unit>()
        val job = launch { q.run { c -> sent += c.key; gate.await(); true } }
        q.press(RemoteCommand.key("down"))
        q.press(RemoteCommand.key("ok"))
        runCurrent()
        // The first is still on its way: a held key adds nothing behind it.
        repeat(20) { q.again(RemoteCommand.key("right")) }
        gate.complete(Unit)
        runCurrent()
        assertEquals(listOf<String?>("down", "ok"), sent)
        q.again(RemoteCommand.key("right"))
        runCurrent()
        assertEquals("right", sent.last())
        job.cancelAndJoin()
    }

    @Test
    fun whatWaitsBehindAFailureIsDropped() = runTest {
        val q = KeyQueue()
        val sent = mutableListOf<String?>()
        repeat(3) { q.press(RemoteCommand.key("down")) }
        val job = launch { q.run { c -> sent += c.key; false } }
        runCurrent()
        assertEquals(1, sent.size)
        q.press(RemoteCommand.key("up"))
        runCurrent()
        assertEquals(listOf<String?>("down", "up"), sent)
        job.cancelAndJoin()
    }

    @Test
    fun aFloodIsBounded() = runTest {
        val q = KeyQueue()
        repeat(100) { q.press(RemoteCommand.key("down")) }
        var n = 0
        val job = launch { q.run { n++; true } }
        runCurrent()
        assertEquals(12, n)
        job.cancelAndJoin()
    }
}
