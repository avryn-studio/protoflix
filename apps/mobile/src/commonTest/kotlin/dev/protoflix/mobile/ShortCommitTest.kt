package dev.protoflix.mobile

import kotlin.test.Test
import kotlin.test.assertEquals

class ShortCommitTest {
    @Test
    fun aCleanBuildShowsTwelveCharacters() {
        assertEquals("28a4f7d80ee4", shortCommit("28a4f7d80ee436d1360b52f2352e654050b03281"))
    }

    @Test
    fun aBuildWithLocalChangesSaysSo() {
        assertEquals("28a4f7d80ee4-dirty", shortCommit("28a4f7d80ee436d1360b52f2352e654050b03281-dirty"))
    }

    @Test
    fun noCommitShowsNothing() {
        assertEquals("", shortCommit(""))
    }
}
