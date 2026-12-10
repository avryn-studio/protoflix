package dev.protoflix.core.update

import android.content.Context
import android.os.Build

/**
 * Who installed the app (ADR 0063). An app installed by a store is updated by that store: it never offers the APK of
 * its server, which Android would refuse anyway once the store signs with its own key. Installed by hand, from the
 * site or by its server's file, it updates from its server as before. Shared by the phone and the TV.
 */
object InstallSource {
    /** The stores that update what they install. */
    val STORES = setOf("com.android.vending")

    /** The package that installed this app, null when Android does not say (by hand, adb, or unknown). */
    fun installer(context: Context): String? = runCatching {
        val pm = context.packageManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            pm.getInstallSourceInfo(context.packageName).installingPackageName
        } else {
            @Suppress("DEPRECATION")
            pm.getInstallerPackageName(context.packageName)
        }
    }.getOrNull()

    /** Whether a store updates this app, so that its server's file is not offered. */
    fun byStore(context: Context): Boolean = updatedByStore(installer(context))

    /** The rule alone, apart from Android. */
    fun updatedByStore(installer: String?): Boolean = installer != null && installer in STORES
}
