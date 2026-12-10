package dev.protoflix.core.api

/*
 * Who made a title and who played in it, read the web's way (web/src/features/title/sections.tsx and
 * features/credits/CreditsPages.tsx): the apps word it, these rules order it.
 */

/** The roles of a title's makers, in the server's order: creators, directors, writers. */
val MAKER_ROLES = listOf("creator", "director", "writer")

/** Someone named on a line of makers, or a portrait of the cast. */
data class Named(val id: String, val name: String, val photoUrl: String? = null, val characters: List<String> = emptyList())

/** One line of makers: the people who share exactly these [roles] (« Réalisation et scénario »). */
data class MakerLine(val roles: List<String>, val people: List<Named>)

/**
 * The makers as lines, one per set of roles: a person who directs and writes shows once, under both. Creators first,
 * then directors, then writers; a shared line before a single one.
 */
fun makerLines(credits: List<Credit>): List<MakerLine> {
    val byPerson = LinkedHashMap<String, Pair<String, MutableSet<String>>>()
    for (c in credits) {
        val id = c.person_id ?: continue
        if (c.role !in MAKER_ROLES) continue
        byPerson.getOrPut(id) { c.name to mutableSetOf() }.second += c.role
    }
    val lines = LinkedHashMap<String, Pair<List<String>, MutableList<Named>>>()
    for ((id, p) in byPerson) {
        val roles = MAKER_ROLES.filter { it in p.second }
        lines.getOrPut(roles.joinToString("+")) { roles to mutableListOf() }.second += Named(id, p.first)
    }
    fun rank(roles: List<String>) = MAKER_ROLES.indexOf(roles.first()) * 10 - roles.size
    return lines.values.map { MakerLine(it.first, it.second) }.sortedBy { rank(it.roles) }
}

/** The actors in the server's order, once each: two parts of one person share a portrait. */
fun actorsOf(credits: List<Credit>): List<Named> {
    val byPerson = LinkedHashMap<String, Named>()
    for (c in credits) {
        val id = c.person_id ?: continue
        if (c.role != "actor" && c.role != "cast") continue
        val known = byPerson[id] ?: Named(id, c.name, c.photo_url)
        val ch = c.character?.takeIf { it.isNotBlank() && it !in known.characters }
        byPerson[id] = known.copy(
            photoUrl = known.photoUrl ?: c.photo_url,
            characters = if (ch != null) known.characters + ch else known.characters,
        )
    }
    return byPerson.values.toList()
}

/** A person's roles across their titles, the most frequent first: « Interprète · Création ». */
fun Person.roles(): List<String> =
    credits.groupingBy { it.role }.eachCount().entries.sortedByDescending { it.value }.map { it.key }

/**
 * What a person did on each title, by title: the character an actor played, or the role in words ([word]; null
 * leaves a role out). Once each.
 */
fun Person.rolesByTitle(word: (String) -> String?): Map<String, List<String>> {
    val by = LinkedHashMap<String, MutableList<String>>()
    for (c in credits) {
        val w = if (c.role == "actor" && !c.character.isNullOrBlank()) c.character else word(c.role)
        if (w.isNullOrBlank()) continue
        val list = by.getOrPut(c.item_id) { mutableListOf() }
        if (w !in list) list += w
    }
    return by
}
