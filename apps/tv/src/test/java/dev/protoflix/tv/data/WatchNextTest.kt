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
}
