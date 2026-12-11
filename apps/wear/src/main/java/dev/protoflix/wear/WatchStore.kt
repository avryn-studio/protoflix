package dev.protoflix.wear

import android.content.Context
import dev.protoflix.core.secure.KeystoreSeal

/**
 * What the watch keeps: the server it uses, and its session sealed by the Keystore as on the phone and the TV (audit
 * V1, 1.10). A copy of the app's files opens nothing elsewhere.
 */
class WatchStore(context: Context) {
    private val prefs = context.getSharedPreferences("watch", Context.MODE_PRIVATE)
    private val seal = KeystoreSeal("protoflix.watch.session")

    var server: String?
        get() = prefs.getString(SERVER, null)
        set(value) = prefs.edit().putString(SERVER, value).apply()

    var token: String?
        get() = prefs.getString(TOKEN, null)?.let(seal::open)
        set(value) = prefs.edit().putString(TOKEN, value?.let(seal::seal)).apply()

    var deviceSecret: String?
        get() = prefs.getString(SECRET, null)?.let(seal::open)
        set(value) = prefs.edit().putString(SECRET, value?.let(seal::seal)).apply()

    /** The server's key, pinned at the first contact (audit V1, 6.6): see [WatchGate]. */
    var serverKey: String?
        get() = prefs.getString(KEY, null)
        set(value) = prefs.edit().putString(KEY, value).apply()

    /** The fingerprint the network announced for the server picked from the list; null for a typed address. */
    var announced: String?
        get() = prefs.getString(ANNOUNCED, null)
        set(value) = prefs.edit().putString(ANNOUNCED, value).apply()

    /** The TV last driven: the remote opens on it. */
    var lastTv: String?
        get() = prefs.getString(LAST_TV, null)
        set(value) = prefs.edit().putString(LAST_TV, value).apply()

    /** Signed out, or the server forgotten: nothing of the session stays. */
    fun forget(server: Boolean) {
        prefs.edit().remove(TOKEN).remove(LAST_TV).apply {
            if (server) remove(SERVER).remove(SECRET).remove(KEY).remove(ANNOUNCED)
        }.apply()
    }

    private companion object {
        const val SERVER = "server"
        const val TOKEN = "token"
        const val SECRET = "device_secret"
        const val LAST_TV = "last_tv"
        const val KEY = "server_key"
        const val ANNOUNCED = "server_fp"
    }
}
