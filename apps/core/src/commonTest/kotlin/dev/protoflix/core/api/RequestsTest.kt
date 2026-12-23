package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class RequestsTest {
    /** What the server writes for a series here with one season, another asked for and a third refused (ADR 0071). */
    @Test
    fun onlyWhatIsMissingCanBeAskedFor() {
        val t = Wire.decodeFromString(
            RequestTitle.serializer(),
            """{"id":"tmdb:series:9","kind":"series","title":"Horizon","year":null,"overview":"","poster_url":null,"item_id":"itm_1",
               "asked":[{"id":"ask_1","season":2,"state":"pending"},{"id":"ask_2","season":3,"state":"refused"}],
               "seasons":[{"number":1,"title":"","year":2020,"episodes":8,"here":true},{"number":2,"title":"","year":null,"episodes":8,"here":false},
                          {"number":3,"title":"","year":null,"episodes":0,"here":false}]}""",
        )
        assertEquals(listOf(3), t.freeSeasons.map { it.number })
        assertFalse(t.wholeFree)
        assertNull(t.askedWhole)
        assertTrue(t.copy(item_id = null).wholeFree)
        assertFalse(t.copy(item_id = null, asked = listOf(AskedPart("ask_3", null, "accepted"))).wholeFree)
    }

    @Test
    fun theListReadsAsTheServerWritesIt() {
        val mine = Wire.decodeFromString(
            MyRequests.serializer(),
            """{"items":[{"id":"ask_1","title_id":"tmdb:movie:1","kind":"movie","title":"Nowhere","year":2019,"season":null,"poster_url":null,
               "state":"refused","reason":"Pas de place","note":"","asked_at":"2026-12-20T10:00:00Z","decided_at":"2026-12-21T10:00:00Z","arrived_at":null,"item_id":null}],
               "waiting":0,"waiting_max":null}""",
        )
        val r = mine.items.single()
        assertEquals("Pas de place", r.reason)
        assertFalse(r.open)
        assertTrue(r.copy(state = "accepted").open)
        assertNull(mine.waiting_max)
    }

    /** The whole of a series: no season sent, not a null the server would refuse. */
    @Test
    fun anAskSaysItsSeasonOnlyWhenThereIsOne() {
        assertEquals("""{"title_id":"x","season":0,"note":""}""", Wire.encodeToString(RequestInput.serializer(), RequestInput("x", 0)))
        assertFalse("season" in Wire.encodeToString(RequestInput.serializer(), RequestInput("x", null)))
    }

    @Test
    fun refusalsOfTheModuleAreNamed() {
        assertEquals(RequestProblem.Limit, requestProblem(ApiError(409, "request_limit_reached", 0)))
        assertNull(requestProblem(ApiError(500, "internal", 0)))
        assertNull(requestProblem(IllegalStateException()))
    }
}
