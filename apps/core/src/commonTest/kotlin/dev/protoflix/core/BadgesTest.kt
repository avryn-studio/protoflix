package dev.protoflix.core

import kotlin.test.Test
import kotlin.test.assertEquals

class BadgesTest {
    @Test
    fun codesAreNeverShown() {
        assertEquals(listOf("4K UHD", "Dolby Vision", "Dolby Atmos", "5.1"), badgeLabels(listOf("2160p", "dolby_vision", "dolby_atmos", "5.1")))
        assertEquals(listOf("HDR10"), badgeLabels(listOf("hdr10", "hdr10plus", "something_new")))
    }
}
