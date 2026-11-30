package dev.protoflix.core.api

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class AddressesTest {
    @Test
    fun httpsComesFirst() {
        assertEquals(listOf("https://192.168.1.20:8096", "http://192.168.1.20:8096"), addressCandidates(" 192.168.1.20:8096/ "))
        assertEquals(listOf("https://media.example"), addressCandidates("https://media.example"))
        assertEquals(listOf("HTTP://box:8096"), addressCandidates("HTTP://box:8096"))
        assertEquals(listOf("https://[fd00::1]:8096", "http://[fd00::1]:8096"), addressCandidates("[fd00::1]:8096"))
        assertEquals(emptyList(), addressCandidates(""))
        assertEquals(emptyList(), addressCandidates("my server"))
    }

    @Test
    fun theTvsPortGoesToPlainHttpOnly() {
        assertEquals(listOf("https://box", "http://box:8097"), addressCandidates("box", httpPort = 8097))
        assertEquals(listOf("https://box:9000", "http://box:9000"), addressCandidates("box:9000", httpPort = 8097))
        assertEquals(listOf("https://[fd00::1]", "http://[fd00::1]:8097"), addressCandidates("[fd00::1]", httpPort = 8097))
    }

    @Test
    fun theFirstServerThatAnswersWins() = runTest {
        val asked = mutableListOf<String>()
        val url = firstAnswering(listOf("https://box", "http://box")) { asked += it; if (it.startsWith("https")) error("no TLS") else true }
        assertEquals("http://box", url)
        assertEquals(listOf("https://box", "http://box"), asked)
        assertEquals("https://box", firstAnswering(listOf("https://box", "http://box")) { true })
        assertNull(firstAnswering(listOf("https://box", "http://box")) { it.startsWith("https") && false })
        assertFailsWith<IllegalStateException> { firstAnswering(listOf("https://box", "http://box")) { error("down") } }
    }
}
