package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals

class PeopleTest {
    private fun c(id: String, name: String, role: String, character: String? = null) = Credit(id, name, role, character)

    /** A director who also writes shows once, on a shared line, before the line of directors alone. */
    @Test
    fun makersShareALineAndComeInTheServersOrder() {
        val lines = makerLines(listOf(
            c("p1", "Villeneuve", "director"), c("p2", "Spaihts", "writer"), c("p1", "Villeneuve", "writer"),
            c("p3", "Herbert", "creator"), c("p4", "Other", "director"), c("p5", "Chalamet", "actor", "Paul"),
        ))
        assertEquals(listOf(listOf("creator"), listOf("director", "writer"), listOf("director"), listOf("writer")), lines.map { it.roles })
        assertEquals(listOf("Villeneuve"), lines[1].people.map { it.name })
    }

    /** Two parts of one actor share a portrait, with both characters. */
    @Test
    fun anActorShowsOnceWithEachCharacter() {
        val a = actorsOf(listOf(c("p1", "Weaving", "actor", "Smith"), c("p2", "Moss", "actor"), c("p1", "Weaving", "actor", "Elrond"), c("p3", "Wachowski", "director")))
        assertEquals(listOf("Weaving", "Moss"), a.map { it.name })
        assertEquals(listOf("Smith", "Elrond"), a[0].characters)
    }

    /** The roles the most frequent first; by title, the character for an actor, the word for the rest. */
    @Test
    fun aPersonsRoles() {
        val p = Person("p1", "Favreau", credits = listOf(
            PersonCredit("t1", "actor", "Happy"), PersonCredit("t2", "director"), PersonCredit("t3", "director"), PersonCredit("t2", "actor"), PersonCredit("t4", "director"),
        ))
        assertEquals(listOf("director", "actor"), p.roles())
        val words = mapOf("actor" to "Interprète", "director" to "Réalisation")
        assertEquals(mapOf("t1" to listOf("Happy"), "t2" to listOf("Réalisation", "Interprète"), "t3" to listOf("Réalisation"), "t4" to listOf("Réalisation")), p.rolesByTitle { words[it] })
    }
}
