package dev.protoflix.core.update

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class InstallSourceTest {
    @Test
    fun onlyTheStoreKeepsTheServersFileAway() {
        assertTrue(InstallSource.updatedByStore("com.android.vending"))
        // By hand, from the site, by the server's own file (Android's package installer), or unknown.
        assertFalse(InstallSource.updatedByStore(null))
        assertFalse(InstallSource.updatedByStore("com.google.android.packageinstaller"))
        assertFalse(InstallSource.updatedByStore("com.android.packageinstaller"))
        assertFalse(InstallSource.updatedByStore("dev.protoflix.tv"))
    }
}
