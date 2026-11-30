package dev.protoflix.mobile

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Account
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.LoginResponse
import dev.protoflix.core.api.originOf
import dev.protoflix.core.api.unregisterPush
import dev.protoflix.core.offline.Shelf
import dev.protoflix.mobile.surfaces.ModuleScreens
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

/** The app's live state: which server, which account. Kept in [Platform.settings] across launches. */
class Session(private val platform: Platform) {
    var server by mutableStateOf(platform.settings[SERVER])
        private set
    var token by mutableStateOf(platform.settings[TOKEN])
        private set
    private var current by mutableStateOf<Account?>(null)

    /** The signed-in account, once the server has said; its id stays on the device, for what is kept offline. */
    var account: Account?
        get() = current
        set(value) {
            current = value
            if (value != null) platform.settings[ACCOUNT_ID] = value.id
        }

    /** Work that must outlive the screen that asked for it: telling the server of a sign-out. */
    private val background = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** Whether this phone has been named to this server: it then knows its accounts. */
    val hasDeviceSecret: Boolean get() = server?.let { deviceSecret(it) } != null

    /**
     * The secret that names this device to the server at [url]. Each server has its own, sent to it alone: another
     * server (a typed address, an announcement on the network, a QR code) never learns it, and cannot replace it.
     */
    fun deviceSecret(url: String): String? {
        val key = secretKey(url) ?: return null
        platform.settings[key]?.let { return it }
        // Before 2026-11-10 one secret served every server: it now belongs to the server it was used with, and only to it.
        val legacy = platform.settings[DEVICE_SECRET] ?: return null
        val was = platform.settings[SERVER] ?: return null
        if (originOf(was) != originOf(url)) return null
        platform.settings[key] = legacy
        platform.settings[DEVICE_SECRET] = null
        return legacy
    }

    private fun secretKey(url: String) = originOf(url)?.let { "$DEVICE_SECRET@$it" }

    /** The account this session is, even without a network: offline copies are its own. */
    val accountId: String? get() = current?.id ?: platform.settings[ACCOUNT_ID]

    /** The titles kept on this device (mobile plan, step 7). */
    @OptIn(ExperimentalTime::class)
    val shelf = Shelf({ platform.settings[SHELF] }, { platform.settings[SHELF] = it }, platform.keeper) {
        Clock.System.now().toEpochMilliseconds()
    }

    /** The app is on screen: what it polls for itself (copies moving) waits while it is not. */
    var foreground by mutableStateOf(true)

    /** A page a notification asks to open: "server" or "downloads". */
    var opening by mutableStateOf<String?>(null)

    /** A link or a magnet shared to the app from another one, waiting for the downloads page. */
    var incoming by mutableStateOf<String?>(null)

    /** The API of the chosen server, with this session's token; null before a server is chosen. */
    val api: Api? get() = server?.let { api(it) }

    /**
     * The API of [url], before it is chosen: to ask whether it is a ProtoFlix server at all. The session's token goes
     * only to the server that gave it, and the device's secret only to the server it belongs to.
     */
    fun api(url: String): Api {
        val origin = originOf(url)
        return Api(url, { token?.takeIf { origin != null && server?.let { originOf(it) } == origin } }, { deviceSecret(url) },
            platform.http, SURFACES_CLIENT)
    }

    /** The modules' screens this account sees on the phone (ADR 0030). */
    val screens = ModuleScreens()

    /** Whether the server has music for this account: its tab shows then. */
    var hasMusic by mutableStateOf(false)

    /** "Réessayer" was pressed on a page that could not load: what the app knows of the server is read again. */
    var retried by mutableStateOf(0)

    /** The server has channels for this account: the live tab shows. */
    var hasLive by mutableStateOf(false)

    /** A newer version of the app on the server (step 9). */
    val updates = AppUpdates(platform.installer)

    val device get() = DeviceInfo(name = platform.deviceName, client = platform.client, client_version = platform.clientVersion)

    fun connect(url: String) {
        platform.settings[SERVER] = url
        server = url
    }

    fun signedIn(r: LoginResponse) {
        // The secret names this device to the server: without it, each sign-in would add another device.
        val key = server?.let { secretKey(it) }
        if (key != null) r.device_secret?.let { platform.settings[key] = it }
        platform.settings[TOKEN] = r.token
        token = r.token
        account = r.account
    }

    /** The server refused the token (401): it already forgot it. The phone signs in again. */
    fun signedOut() {
        platform.settings[TOKEN] = null
        platform.settings[ACCOUNT_ID] = null
        token = null
        current = null
    }

    /**
     * The person signs out. The server is told with the token being given up (read before it is forgotten), from a
     * scope that outlives the screen: it ends the session and stops its pushes. The phone stops its checks, forgets
     * its push key and the modules' screens. The copies kept offline stay: only their account sees them.
     */
    fun signOut() {
        val s = server
        val t = token
        if (s != null && t != null) {
            val api = Api(s, { t }, { deviceSecret(s) }, platform.http, SURFACES_CLIENT)
            background.launch {
                runCatching { api.unregisterPush() }
                runCatching { api.logout() }
            }
        }
        platform.signedOut()
        screens.clear()
        signedOut()
    }

    /**
     * Back to choosing a server, signed out. [dropCopies]: the person forgets that server (its copies kept on this phone
     * go); changing server to sign in elsewhere keeps them, for when they come back.
     */
    fun forgetServer(dropCopies: Boolean = false) {
        val s = server
        signOut()
        if (dropCopies && s != null) background.launch { runCatching { shelf.drop(s) } }
        platform.settings[SERVER] = null
        server = null
    }

    private companion object {
        const val SERVER = "server"
        const val TOKEN = "token"
        const val DEVICE_SECRET = "device_secret"
        const val ACCOUNT_ID = "account_id"
        const val SHELF = "offline_shelf"

        /** The name modules know this app by, for their screens; the device keeps its own (platform.client). */
        const val SURFACES_CLIENT = "mobile"
    }
}
