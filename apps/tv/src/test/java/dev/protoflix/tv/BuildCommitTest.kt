package dev.protoflix.tv

import org.junit.Assert.assertTrue
import org.junit.Test

// Security audit V1, 8.3: every APK says which commit it was built from.
class BuildCommitTest {
    @Test
    fun theApkNamesItsCommit() {
        assertTrue(BuildConfig.COMMIT, Regex("[0-9a-f]{40}(-dirty)?").matches(BuildConfig.COMMIT))
    }
}
