package dev.protoflix.mobile.remote

import dev.protoflix.core.remote.RemoteAnswer
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteEvent
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.mobile.cast.CastDevice
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** What the phone believes of a TV, from what that TV says (ADR 0044). */
class CastTest {
    private fun tv(state: RemoteState? = RemoteState(passes = true, front = true), id: String = "dev_1", name: String = "Sony BRAVIA", canLaunch: Boolean = true) =
        RemoteTarget(id, name, "Alice", same_account = true, allowed = true, can_launch = canLaunch, state = state)

    private fun says(t: RemoteTarget) = Cast.heard(RemoteEvent.State(t))

    @BeforeTest
    fun clean() {
        Cast.targets = emptyList()
        Cast.receivers = emptyList()
        Cast.active = null
        Cast.trip = null
        Cast.unanswered = null
        Cast.waiting = null
        Cast.dismiss()
        Cast.last = null
    }

    @Test
    fun aPressIsOverWhenTheTvSaysItTookIt() {
        Cast.targets = listOf(tv())
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.pause, id = "B")
        says(tv(RemoteState(passes = true, last_command = "A")))
        assertNotNull(Cast.trip, "an earlier press is not this one")
        says(tv(RemoteState(passes = true, last_command = "B")))
        assertNull(Cast.trip)
    }

    @Test
    fun aTitleIsReceivedThenStarted() {
        Cast.targets = listOf(tv())
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.play("itm_2"), id = "B", before = "itm_1")
        says(tv(RemoteState(screen = "player", item_id = "itm_1", passes = true, last_command = "B")))
        assertTrue(Cast.trip!!.received, "what played before is not the new title")
        says(tv(RemoteState(screen = "player", item_id = "itm_2", passes = true, last_command = "B")))
        assertNull(Cast.trip)
    }

    @Test
    fun aTitleTheTvCannotPlayIsSaid() {
        Cast.targets = listOf(tv())
        Cast.active = "dev_1"
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.play("itm_2"), id = "B")
        says(tv(RemoteState(screen = "player", error = "cannot_play", passes = true, last_command = "B")))
        assertEquals(Cast.Problem.Failed, Cast.problem)
        assertNull(Cast.trip)
    }

    @Test
    fun aTvOfBeforeIsNeverCalledSilent() {
        Cast.targets = listOf(tv(RemoteState()))
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.pause, id = "B")
        says(tv(RemoteState()))
        assertNull(Cast.trip)
        assertNull(Cast.unanswered)
    }

    @Test
    fun aLateAnswerTakesTheWarningAway() {
        Cast.targets = listOf(tv())
        Cast.unanswered = Cast.Trip("dev_1", RemoteCommand.pause, id = "B")
        says(tv(RemoteState(passes = true, last_command = "B")))
        assertNull(Cast.unanswered)
    }

    @Test
    fun aTvThatLeftStaysListedAsOff() {
        Cast.targets = listOf(tv(), tv(id = "dev_2", name = "Chambre"))
        Cast.active = "dev_1"
        says(tv(null).copy(gone = true))
        assertEquals(listOf("dev_2", "dev_1"), Cast.targets.map { it.device_id })
        assertTrue(Cast.targets.last().offline)
        assertNull(Cast.active)
        assertNull(Cast.near())
    }

    @Test
    fun theRemoteStaysNearWhenNothingPlays() {
        Cast.targets = listOf(tv())
        assertNull(Cast.near(), "a TV this phone does not drive")
        Cast.active = "dev_1"
        assertEquals("dev_1", Cast.near()?.device_id)
    }

    @Test
    fun oneTvIsOneLine() {
        val cast = CastDevice("c1", "Salon", "BRAVIA", "192.168.1.9", 8009)
        Cast.receivers = listOf(cast, CastDevice("c2", "Cuisine", "Chromecast", "192.168.1.9", 8009))
        Cast.targets = listOf(tv())
        assertEquals(listOf("Cuisine"), Cast.otherReceivers().map { it.name })
        // ProtoFlix closed there, and not allowed to open: Google Cast is what works.
        Cast.targets = listOf(tv(RemoteState(passes = true, front = false), canLaunch = false))
        assertEquals(2, Cast.otherReceivers().size)
        // Off, or not there at all.
        Cast.targets = listOf(tv(null).copy(offline = true))
        assertEquals(2, Cast.otherReceivers().size)
        assertFalse(Cast.closed(tv(RemoteState())), "a TV of before does not say whether it is open")
    }

    @Test
    fun oneLineBeforeTheAccordToo() {
        Cast.receivers = listOf(CastDevice("c1", "HYUNDAI 4K Android TV", "HYUNDAI 4K Android TV", "192.168.1.9", 8009))
        Cast.targets = listOf(tv().copy(name = "KONKA HYUNDAI 4K Android TV", allowed = false, state = null))
        assertTrue(Cast.otherReceivers().isEmpty())
    }

    @Test
    fun anOlderServerGetsNoWordItDoesNotKnow() {
        val series = RemoteCommand.play("itm_1", "itm_2").copy(up_next = true)
        assertEquals(RemoteCommand.play("itm_1", "itm_2"), Cast.to(tv().copy(as_me = false, up_next = false), series, own = true))
        val today = tv().copy(as_me = true, up_next = true)
        assertEquals(true, Cast.to(today, series, own = false).up_next)
        assertEquals("me", Cast.to(today, series, own = true).playAs)
        assertNull(Cast.to(today, series, own = true).up_next)
    }

    @Test
    fun twoTvsOfOneModelStayTwo() {
        Cast.receivers = listOf(CastDevice("c1", "Salon", "BRAVIA", "192.168.1.9", 8009), CastDevice("c2", "Chambre", "BRAVIA", "192.168.1.9", 8009))
        Cast.targets = listOf(tv())
        assertEquals(2, Cast.otherReceivers().size)
    }

    @Test
    fun aPairedTvIsReachedWithProtoFlixClosed() {
        val closed = tv(RemoteState(passes = true, front = false), canLaunch = false)
        assertTrue(Cast.closed(closed))
        assertFalse(Cast.closed(closed.copy(system = "paired")), "the server opens it")
        Cast.targets = listOf(closed.copy(system = "paired", offline = true, state = null))
        assertEquals("dev_1", Cast.choice()?.device_id)
    }

    @Test
    fun nobodyAtTheTvIsSaid() {
        Cast.waiting = "dev_1"
        Cast.gaveUp("dev_1")
        assertNull(Cast.waiting)
        assertEquals(Cast.Problem.NobodyAnswered, Cast.problem)
        // Answered meanwhile: nothing to say.
        Cast.problem = null
        Cast.waiting = "dev_1"
        Cast.heard(RemoteEvent.Answer(RemoteAnswer("r", "dev_1", true)))
        Cast.gaveUp("dev_1")
        assertNull(Cast.problem)
    }

    @Test
    fun theRemoteAlwaysOpensOnSomething() {
        Cast.targets = emptyList()
        assertNull(Cast.choice(), "no TV at all: the page says what to do")
        val off = tv(null, id = "dev_1", name = "Atelier").copy(offline = true)
        Cast.targets = listOf(off)
        assertEquals("dev_1", Cast.choice()?.device_id, "off, it is still shown")
        Cast.targets = listOf(tv(id = "dev_2", name = "Chambre"), tv(id = "dev_3", name = "Salon"), off)
        assertEquals("dev_2", Cast.choice()?.device_id)
        Cast.last = "dev_3"
        assertEquals("dev_3", Cast.choice()?.device_id, "the one driven last")
        Cast.last = "dev_1"
        assertEquals("dev_2", Cast.choice()?.device_id, "that one is off")
        Cast.active = "dev_3"
        assertEquals("dev_3", Cast.choice()?.device_id)
    }

    @Test
    fun theBarShowsATitleFromThePressOn() {
        Cast.targets = listOf(tv())
        assertNull(Cast.near())
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.pause)
        assertNull(Cast.near())
        Cast.trip = Cast.Trip("dev_1", RemoteCommand.play("itm_1"))
        assertEquals("dev_1", Cast.near()?.device_id)
    }

    @Test
    fun aTitleThatFailedCanBeSentAgain() {
        Cast.targets = listOf(tv())
        Cast.active = "dev_1"
        val sent = Cast.Trip("dev_1", RemoteCommand.play("itm_2"), id = "B")
        Cast.trip = sent
        says(tv(RemoteState(passes = true, error = "screen_saver", last_command = "B")))
        assertEquals(Cast.Problem.Asleep, Cast.problem)
        assertEquals(sent.command, Cast.retry?.command)
        Cast.dismiss()
        assertNull(Cast.retry)
    }

    @Test
    fun aPlaylistGoesOnlyToItsOwner() {
        Cast.targets = listOf(tv(), tv(id = "dev_2").copy(same_account = false))
        assertEquals(1, Cast.offered(RemoteCommand.music(listOf("pll_1"))).size)
        assertEquals(2, Cast.offered(RemoteCommand.music(listOf("alb_1"))).size)
        assertEquals(2, Cast.offered(null).size)
    }

    @Test
    fun typingGoesWhereTheTvWaitsForIt() {
        val inApp = tv(RemoteState(front = true)).copy(keyboard = true)
        assertEquals(Cast.Typing.App, Cast.typingOf(inApp))
        assertEquals(Cast.Typing.App, Cast.typingOf(inApp.copy(system = "paired")))
        val elsewhere = tv(RemoteState(front = false)).copy(keyboard = true)
        assertEquals(Cast.Typing.None, Cast.typingOf(elsewhere))
        assertEquals(Cast.Typing.None, Cast.typingOf(elsewhere.copy(system = "paired")))
        assertEquals(Cast.Typing.System, Cast.typingOf(elsewhere.copy(system = "paired", system_search = "YouTube")))
        assertEquals(Cast.Typing.System, Cast.typingOf(elsewhere.copy(system = "paired", system_typing = true)))
        assertEquals(Cast.Typing.None, Cast.typingOf(null))
    }
}
