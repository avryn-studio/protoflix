package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ApiErrorTest {
    private val id = "4f2a1c9e0b7d55aa66bb77cc88dd99ee"

    @Test
    fun aServerErrorHasItsShortReference() {
        assertEquals("4f2a1c9e0b7d", ApiError(500, "internal", 0, id).reference)
        assertEquals("4f2a1c9e0b7d", ApiError(503, "unavailable", 0, id).reference)
    }

    @Test
    fun aRefusalOrAnUnknownRequestHasNone() {
        assertNull(ApiError(403, "forbidden", 0, id).reference)
        assertNull(ApiError(500, "internal").reference)
    }
}
