package dev.protoflix.tv.data

import dev.protoflix.tv.ui.Screen
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class WatchNextTest {
    @Test
    fun aLinkComesBackAsTheScreenItOpens() {
        assertEquals(Screen.Player("itm_01ABC", null), screenOfDeepLink(deepLinkTo("itm_01ABC", null)))
        assertEquals(Screen.Player("itm_01ABC", "itm_02DEF"), screenOfDeepLink(deepLinkTo("itm_01ABC", "itm_02DEF")))
    }

    @Test
    fun anOldProgramOfASeriesOpensTheEpisodeTheServerNamesNow() {
        // The row still named S02E17, where an evening of chained episodes began; the server says E21 comes next.
        val old = Screen.Player("itm_E17", "itm_LOST")
        assertEquals(Screen.Player("itm_E21", "itm_LOST"), rowTarget(old, "itm_E21"))
        assertEquals(old, rowTarget(old, "itm_E17"))
        assertEquals(old, rowTarget(old, null)) // no answer, or the series seen to the end: the program's own episode
        assertEquals(old, rowTarget(old, "../x"))
        // A film has no series to ask.
        val film = Screen.Player("itm_FILM", null)
        assertEquals(film, rowTarget(film, "itm_OTHER"))
    }

    @Test
    fun anythingElseOpensNothing() {
        for (bad in listOf(
            null, "", "not a link", "https://evil/play/itm_1", "protoflix://other/itm_1", "protoflix://play/",
            "protoflix://play/../../secret", "protoflix://play/itm_1/more", "protoflix://play/itm_1?parent=../x",
        )) {
            assertNull(bad, screenOfDeepLink(bad))
        }
    }
}

class PairingLinkTest {
    @Test
    fun theLinkCarriesTheCodeToTheServersPage() {
        assertEquals("http://s:8097/appareil?code=ABCD-2345", dev.protoflix.tv.ui.screens.pairingLink("http://s:8097/", "ABCD-2345"))
    }

    @Test
    fun theAddressIsShownAsItIsTyped() {
        // No scheme to copy from the couch, no trailing slash: a phone's browser takes « 192.168.1.20:8096/appareil » as is.
        assertEquals("192.168.1.20:8096/appareil", dev.protoflix.tv.ui.screens.readableAddress("http://192.168.1.20:8096/"))
        assertEquals("films.exemple.fr/pf/appareil", dev.protoflix.tv.ui.screens.readableAddress("https://films.exemple.fr/pf"))
    }
}
