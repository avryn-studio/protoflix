package dev.protoflix.core.playback

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class IsolatedProcessTest {
    @Test
    fun anAppsOwnUidIsNotIsolated() {
        assertFalse(IsolatedProcess.isIsolatedUid(10_123))
        assertFalse(IsolatedProcess.isIsolatedUid(1_000))
        // The same app for a second user of the TV.
        assertFalse(IsolatedProcess.isIsolatedUid(1_010_123))
    }

    @Test
    fun isolatedUidsAreKnownForEveryUser() {
        assertTrue(IsolatedProcess.isIsolatedUid(99_000))
        assertTrue(IsolatedProcess.isIsolatedUid(99_999))
        assertTrue(IsolatedProcess.isIsolatedUid(1_099_042))
        // The app zygote's isolated range (Android 10 and later).
        assertTrue(IsolatedProcess.isIsolatedUid(90_000))
        assertFalse(IsolatedProcess.isIsolatedUid(89_999))
        assertFalse(IsolatedProcess.isIsolatedUid(100_000))
    }
}
