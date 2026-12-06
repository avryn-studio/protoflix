package dev.protoflix.core.playback

import android.os.Build
import android.os.Process

/**
 * Whether this process is one Android isolated (`android:isolatedProcess`): FFmpeg's sound decoding runs in one
 * (IsolatedAudioService, audit V1 zone 12). Android starts the app's Application there too, but such a process has
 * no storage: `getSharedPreferences` throws, and the app's start must do nothing app-wide (2026-12-06, every DTS-HD
 * film failed on the TV).
 */
object IsolatedProcess {
    fun current(): Boolean =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) Process.isIsolated() else isIsolatedUid(Process.myUid())

    /**
     * Android 8 has no public `Process.isIsolated()`: an isolated process is known by its uid's app id, in Android's
     * isolated range (99000–99999), or the app zygote's (90000–98999, Android 10 and later).
     */
    fun isIsolatedUid(uid: Int): Boolean = (uid % PER_USER_RANGE) in FIRST_ZYGOTE_ISOLATED..LAST_ISOLATED

    private const val PER_USER_RANGE = 100_000
    private const val FIRST_ZYGOTE_ISOLATED = 90_000
    private const val LAST_ISOLATED = 99_999
}
