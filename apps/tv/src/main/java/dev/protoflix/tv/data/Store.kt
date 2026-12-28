package dev.protoflix.tv.data

import android.content.Context
import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Account
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.LoginResponse
import dev.protoflix.core.api.Unreachable
import kotlinx.coroutines.flow.first
import dev.protoflix.core.api.isHttps
import dev.protoflix.core.api.originOf
import dev.protoflix.core.secure.KeystoreSeal
import dev.protoflix.tv.ui.design.Effects
import dev.protoflix.tv.ui.design.EffectsPolicy
import dev.protoflix.tv.ui.design.EffectsPreset
import dev.protoflix.tv.ui.saver.SaverKind

/**
 * What this TV remembers: its server, its device secret, its session, and how it should look.
 *
 * The session token and the device secret are sealed by the Keystore, never written in clear, like the phone's
 * (audit V1, 1.10). The device secret is kept per server: given to one, it is never shown to the next one connected.
 * Values written in clear by an older version are sealed on first read; the old single device secret goes to the
 * server it was made for, the one remembered.
 */
class Store(context: Context) {
    private val prefs: SharedPreferences = context.getSharedPreferences("protoflix", Context.MODE_PRIVATE)
    private val seal = KeystoreSeal("protoflix.tv.settings")

    /** Secrets the Keystore could not seal: kept for this run only, never written in clear. */
    private val unsealed = java.util.concurrent.ConcurrentHashMap<String, String>()

    private fun secret(key: String): String? {
        unsealed[key]?.let { return it }
        val raw = prefs.getString(key, null) ?: return null
        if (!seal.isSealed(raw)) {
            putSecret(key, raw)
            return raw
        }
        return seal.open(raw)
    }

    private fun putSecret(key: String, value: String?) {
        unsealed.remove(key)
        val stored = value?.let { v -> runCatching { seal.seal(v) }.getOrElse { unsealed[key] = v; null } }
        prefs.edit().apply { if (stored == null) remove(key) else putString(key, stored) }.apply()
    }

    var server: String?
        get() = prefs.getString("server", null)
        set(v) = prefs.edit().putString("server", v).apply()

    /** The HTTPS address the viewer left, with their agreement, for a plain HTTP one: gone back to once it answers. */
    var secure: String?
        get() = prefs.getString("secure_server", null)
        set(v) = prefs.edit().putString("secure_server", v).apply()

    /** What the server said of its meeting point (ADR 0067): `host:port`, or off; public, so kept in clear. */
    var awayMeet: String?
        get() = prefs.getString("away_meet", null)
        set(v) = prefs.edit().putString("away_meet", v).apply()

    var token: String?
        get() = secret("token")
        set(v) = putSecret("token", v)

    /** The secret this TV holds for the current server, null without one. */
    var deviceSecret: String?
        get() {
            val key = deviceKey() ?: return null
            secret(key)?.let { return it }
            val old = secret(LEGACY_DEVICE_SECRET) ?: return null
            putSecret(key, old)
            putSecret(LEGACY_DEVICE_SECRET, null)
            return old
        }
        set(v) {
            deviceKey()?.let { putSecret(it, v) }
        }

    private fun deviceKey(): String? = server?.let { originOf(it) }?.let { "device_secret@$it" }

    /** The key [server] proved at sign-in (audit V1, 6.6), per address; public, so kept in clear. */
    fun pinnedKey(server: String): String? = originOf(server)?.let { prefs.getString("server_key@$it", null) }

    fun pin(server: String, key: String?) {
        val origin = originOf(server) ?: return
        prefs.edit().apply { if (key == null) remove("server_key@$origin") else putString("server_key@$origin", key) }.apply()
    }

    /** The server proved its pinned key at [to]: it is remembered there, with its pin and this TV's secret for it. */
    fun moveServer(to: String) {
        val from = server ?: return
        val key = pinnedKey(from)
        val secret = deviceSecret
        server = to
        pin(to, key)
        if (secret != null) deviceSecret = secret
        if (originOf(from) != originOf(to)) {
            pin(from, null)
            originOf(from)?.let { putSecret("device_secret@$it", null) }
        }
    }

    var skipIntro: Boolean
        get() = prefs.getBoolean("skip_intro", false)
        set(v) = prefs.edit().putBoolean("skip_intro", v).apply()

    var autoplayNext: Boolean
        get() = prefs.getBoolean("autoplay_next", true)
        set(v) = prefs.edit().putBoolean("autoplay_next", v).apply()

    var showPerf: Boolean
        get() = prefs.getBoolean("show_perf", false)
        set(v) = prefs.edit().putBoolean("show_perf", v).apply()

    var quality: String
        get() = prefs.getString("quality", "auto") ?: "auto"
        set(v) = prefs.edit().putString("quality", v).apply()

    /** How long the picture waits for the sound, in ms: a sound bar's own delay, which the TV does not report. */
    var audioDelayMs: Int
        get() = prefs.getInt("audio_delay_ms", 0)
        set(v) = prefs.edit().putInt("audio_delay_ms", v).apply()

    /** Which screen saver this TV shows (ADR 0043): the library's pictures, or a fireside. */
    var saver: SaverKind
        get() = runCatching { SaverKind.valueOf(prefs.getString("saver", null) ?: "") }.getOrDefault(SaverKind.Pictures)
        set(v) = prefs.edit().putString("saver", v.name).apply()

    /** How many lines this TV draws a hearth with, once it has shown that it cannot hold more. */
    fun hearthHeight(of: String): Int = prefs.getInt("hearth_$of", 1080)
    fun setHearthHeight(of: String, lines: Int) = prefs.edit().putInt("hearth_$of", lines).apply()

    /* Effects */

    var preset: EffectsPreset
        get() = runCatching { EffectsPreset.valueOf(prefs.getString("fx_preset", null) ?: "") }.getOrDefault(EffectsPreset.Auto)
        set(v) = prefs.edit().putString("fx_preset", v.name).apply()

    var customEffects: Effects
        get() {
            val d = EffectsPolicy.Balanced
            return Effects(
                dissolves = prefs.getBoolean("fx_dissolves", d.dissolves),
                drift = prefs.getBoolean("fx_drift", d.drift),
                ambient = prefs.getBoolean("fx_ambient", d.ambient),
                focusMotion = prefs.getBoolean("fx_focus", d.focusMotion),
                sharpImages = prefs.getBoolean("fx_sharp", d.sharpImages),
                flourish = prefs.getBoolean("fx_flourish", d.flourish),
            )
        }
        set(v) = prefs.edit()
            .putBoolean("fx_dissolves", v.dissolves).putBoolean("fx_drift", v.drift).putBoolean("fx_ambient", v.ambient)
            .putBoolean("fx_focus", v.focusMotion).putBoolean("fx_sharp", v.sharpImages).putBoolean("fx_flourish", v.flourish).apply()

    /** What the books keep: places, bookmarks not told yet, how the pages look (ADR 0073). */
    fun read(key: String): String? = prefs.getString(key, null)
    fun write(key: String, value: String?) = prefs.edit().putString(key, value).apply()

    fun clearSession() {
        putSecret("token", null)
    }

    private companion object {
        const val LEGACY_DEVICE_SECRET = "device_secret"
    }
}

/** The app's live state: who is connected to what. */
class Session(private val store: Store) {
    var server by mutableStateOf(store.server)
        private set
    var token by mutableStateOf(store.token)
        private set
    var account by mutableStateOf<Account?>(null)

    /**
     * The server whose pinned key proved itself in this run (ServerGuard, audit V1, 6.6). Until it is the current one,
     * neither the token nor the device secret leaves the TV: an API call fails as if the server could not be reached.
     */
    private val verifiedAt = kotlinx.coroutines.flow.MutableStateFlow<String?>(null)
    var verified: String?
        get() = verifiedAt.value
        set(v) { verifiedAt.value = v }

    /** The network the TV is on now (ServerGuard sets it), and the one the proof was made on. */
    var network: () -> Any? = { null }
    @Volatile var verifiedOn: Any? = null

    /** The proof was made on another network than this one, or ran out: dropped, and asked again (ServerGuard). */
    var onNetworkMoved: (() -> Unit)? = null

    /**
     * Whether [base] proved its key, on the network the TV is on now. Read at each request, not only from Android's
     * network callback, which can come after the first requests on the new network.
     */
    private fun stillValid(base: String): Boolean {
        if (verified != base || server != base) return false
        // Another network, or a proof that no longer counts (a broken connection to the server, five minutes gone).
        if (network() != verifiedOn || !Proof.holds(base)) {
            verified = null
            onNetworkMoved?.invoke()
            return false
        }
        return true
    }

    /** Waits, 15 s at most, for [base] to prove its key: what a request carrying a secret does before it leaves. */
    suspend fun awaitSendable(base: String): Boolean =
        stillValid(base) || kotlinx.coroutines.withTimeoutOrNull(15_000) { verifiedAt.first { it == base } } != null

    fun sendable(): Boolean = server?.let { stillValid(it) } ?: false

    val api: Api? get() = server?.let { base ->
        tvApi(
            base,
            { token?.also { notVerifiedYet(base) } },
            { store.deviceSecret?.also { notVerifiedYet(base) } },
            ready = { if (!awaitSendable(base)) throw Unreachable(IllegalStateException("server identity not verified")) },
        )
    }

    /** Checked against the address the Api was made for: one kept from before a move sends nothing. */
    private fun notVerifiedYet(base: String) {
        if (!stillValid(base)) throw Unreachable(IllegalStateException("server identity not verified"))
    }

    /**
     * The token for a request of the player or the images to [base], null without one. Blocks its OkHttp thread until
     * the server proved its key, and fails as a network error without the proof.
     */
    fun bearer(base: String): String? {
        val t = token ?: return null
        val ok = stillValid(base) || kotlinx.coroutines.runBlocking { awaitSendable(base) }
        if (!ok || server != base) throw java.io.IOException("server identity not verified")
        return t
    }

    /** Called when another server is chosen, to check it before anything is sent. */
    var onServerChosen: (() -> Unit)? = null

    fun connect(url: String) {
        store.server = url
        store.secure = null
        server = url
        askAgain()
        onServerChosen?.invoke()
    }

    /**
     * The plain HTTP address where the pinned server's proof was given, waiting for the viewer's answer; null when
     * nothing is asked. The proof does not tell the server from a device relaying to it (audit of December 2026, D1).
     */
    var offered by mutableStateOf<String?>(null)
        private set

    /** The viewer said no: not asked again before another network, another try or another start. */
    @Volatile private var refused = false

    /** The question was asked and stands, or was answered no: looking on the network again would change nothing. */
    val asked: Boolean get() = offered != null || refused

    /**
     * The server proved its pinned key at a new address (ServerGuard): it is followed there. Not from a server known
     * over HTTPS to a plain HTTP address, unless the viewer [agreed]: it is then [offered], nothing moves, and this is
     * false.
     */
    fun moveTo(url: String, agreed: Boolean = false): Boolean {
        val https = server?.takeIf(::isHttps) ?: store.secure
        if (https != null && !isHttps(url) && !agreed) {
            if (!refused) offered = url
            return false
        }
        val from = server
        store.moveServer(url)
        if (from != null && from != url) onMoved?.invoke(from, url)
        store.secure = https.takeIf { !isHttps(url) }
        server = url
        offered = null
        return true
    }

    /** The viewer keeps the HTTPS address. */
    fun refuseToMove() {
        refused = true
        offered = null
    }

    /** The question no longer stands: the server answers at its address again. */
    fun stopAsking() {
        offered = null
    }

    /** Another network, or another try: a question asked before says nothing of this one. */
    fun askAgain() {
        refused = false
        offered = null
    }

    fun forgetServer() {
        verified = null
        server?.let { store.pin(it, null); onForgotten?.invoke(it) }
        onSignedOut?.invoke()
        store.server = null
        store.secure = null
        askAgain()
        store.clearSession()
        server = null
        token = null
        account = null
    }

    fun signedIn(r: LoginResponse) {
        r.device_secret?.let { store.deviceSecret = it }
        store.token = r.token
        token = r.token
        account = r.account
        onSignedIn?.invoke()
    }

    /** After a sign-in: the key the server just proved is pinned (ServerGuard). */
    var onSignedIn: (() -> Unit)? = null

    var onSignedOut: (() -> Unit)? = null

    /** The same server is reached at another address. */
    var onMoved: ((from: String, to: String) -> Unit)? = null
    var onForgotten: ((server: String) -> Unit)? = null

    fun signedOut() {
        onSignedOut?.invoke()
        store.clearSession()
        token = null
        account = null
    }
}
