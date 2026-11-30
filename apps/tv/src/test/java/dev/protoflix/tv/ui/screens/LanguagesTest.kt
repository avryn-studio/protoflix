package dev.protoflix.tv.ui.screens

import org.junit.Assert.assertEquals
import org.junit.Test

class LanguagesTest {
    @Test
    fun aChoiceComesFirstAndKeepsTheRest() {
        assertEquals(listOf("en", "fr", "de"), preferFirst(listOf("fr", "en", "de"), "en"))
        assertEquals(listOf("fr"), preferFirst(emptyList(), "fr"))
    }
}
