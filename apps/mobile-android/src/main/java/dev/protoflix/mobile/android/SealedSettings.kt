package dev.protoflix.mobile.android

import android.content.SharedPreferences
import dev.protoflix.core.secure.KeystoreSeal
import dev.protoflix.mobile.Settings

/**
 * The app's settings, the secrets among them sealed with a key of Android's Keystore: the session token and the
 * device secret are never written in clear, and the key never leaves the phone's secure hardware where it has one.
 * A value written before this class is read as it was and sealed at once. A value the key no longer opens (a key
 * lost, a backup restored elsewhere) reads as absent: the account signs in again.
 */
class SealedSettings(private val prefs: SharedPreferences) : Settings {
    /** Secrets the Keystore could not seal (no Keystore, a failing one): kept for this run only, never written in clear. */
    private val unsealed = java.util.concurrent.ConcurrentHashMap<String, String>()

    private fun secret(key: String) = key in SECRETS || SECRET_PREFIXES.any { key.startsWith(it) }

    override fun get(key: String): String? {
        unsealed[key]?.let { return it }
        val raw = prefs.getString(key, null) ?: return null
        if (!secret(key)) return raw
        if (!seal.isSealed(raw)) {
            set(key, raw) // written in clear by an older version: sealed now
            return raw
        }
        return seal.open(raw)
    }

    override fun set(key: String, value: String?) {
        unsealed.remove(key)
        val stored = when {
            value == null -> null
            secret(key) -> runCatching { seal.seal(value) }.getOrElse {
                unsealed[key] = value
                null
            }
            else -> value
        }
        prefs.edit().apply { if (stored == null) remove(key) else putString(key, stored) }.apply()
    }

    private companion object {
        val SECRETS = setOf("token", "device_secret", Push.KEY)
        /** Secrets kept per server: device_secret@<origin>. */
        val SECRET_PREFIXES = listOf("device_secret@")
        /** The phone's key, made by earlier versions under this name: its sealed values still open. */
        val seal = KeystoreSeal("protoflix.settings")
    }
}
