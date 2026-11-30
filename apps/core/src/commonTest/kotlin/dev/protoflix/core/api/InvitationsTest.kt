package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class InvitationsTest {
    @Test
    fun aLinkGivesItsServerAndCode() {
        assertEquals(InvitationRef("https://pf.example.org", "Ab3_x-9QzK"), parseInvitation(" https://pf.example.org/invitation/Ab3_x-9QzK "))
        assertEquals(InvitationRef("http://192.168.1.20:8096/pf", "abcd1234"), parseInvitation("http://192.168.1.20:8096/pf/invitation/abcd1234/?x=1"))
    }

    @Test
    fun aCodeAloneHasNoServer() {
        assertEquals(InvitationRef(null, "Ab3_x-9QzK"), parseInvitation("Ab3_x-9QzK"))
    }

    @Test
    fun anythingElseIsRefused() {
        assertNull(parseInvitation(""))
        assertNull(parseInvitation("bonjour à tous"))
        assertNull(parseInvitation("javascript:alert(1)/invitation/abc"))
        assertNull(parseInvitation("https://pf.example.org/invitation/"))
        assertNull(parseInvitation("https://pf.example.org/invitation/a b"))
    }
}
