package dev.protoflix.tv.ui.player

import dev.protoflix.core.api.Account
import dev.protoflix.core.api.AccountPolicy
import dev.protoflix.core.api.ApiError
import dev.protoflix.tv.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SubtitleSearchTest {
    @Test
    fun `only an administrator or an account that may download adds subtitles`() {
        assertTrue(Account(id = "a", role = "admin").mayFetch)
        assertTrue(Account(id = "a", role = "adult", policy = AccountPolicy(downloads_allowed = true)).mayFetch)
        assertFalse(Account(id = "a", role = "adult").mayFetch)
        assertFalse(Account(id = "a", role = "child", policy = AccountPolicy(downloads_allowed = false)).mayFetch)
    }

    @Test
    fun `the server's reasons become the viewer's words`() {
        assertEquals(R.string.subs_unavailable, subsErrorText(ApiError(409, "subtitles_unavailable")))
        assertEquals(R.string.subs_full, subsErrorText(ApiError(409, "subtitles_full")))
        assertEquals(R.string.subs_not_text, subsErrorText(ApiError(422, "subtitles_not_text")))
        assertEquals(R.string.subs_duplicate, subsErrorText(ApiError(409, "subtitles_duplicate")))
        assertEquals(R.string.subs_refused, subsErrorText(ApiError(422, "subtitles_refused")))
        assertEquals(R.string.subs_refused, subsErrorText(ApiError(429, "subtitles_quota")))
        assertEquals(R.string.subs_busy, subsErrorText(ApiError(429, "subtitles_busy")))
        assertEquals(R.string.subs_login, subsErrorText(ApiError(422, "subtitles_login")))
        assertEquals(R.string.subs_forbidden, subsErrorText(ApiError(403, "forbidden")))
        assertEquals(R.string.subs_service_down, subsErrorText(ApiError(502, "upstream")))
        assertEquals(R.string.subs_failed, subsErrorText(IllegalStateException("no title")))
    }
}
