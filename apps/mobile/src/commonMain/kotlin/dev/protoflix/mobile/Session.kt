package dev.protoflix.mobile

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Account
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.LoginResponse
import dev.protoflix.core.api.isHttps
import dev.protoflix.core.api.originOf
import dev.protoflix.core.api.unregisterPush
import dev.protoflix.core.books.BookRoom
import dev.protoflix.core.books.BookShelf
import dev.protoflix.core.books.Places
import dev.protoflix.core.offline.Shelf
import dev.protoflix.mobile.ui.nowMs
import dev.protoflix.mobile.ui.zoneOffsetMs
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

    /** The books: where one stands in each, those kept here, and what waits to be told (ADR 0073). */
    val books: BookRoom by lazy {
        BookRoom(
            Places({ platform.settings[BOOK_PLACES] }, { platform.settings[BOOK_PLACES] = it }, ::nowMs),
            BookShelf({ platform.settings[BOOK_SHELF] }, { platform.settings[BOOK_SHELF] = it }, platform.books),
            // Its state is the screens': always on the main thread.
            CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),
            api = { api.takeIf { token != null && !changed } }, account = { accountId }, server = { server }, now = ::nowMs, offsetMs = ::zoneOffsetMs,
            load = { platform.settings[it] }, save = { k, v -> platform.settings[k] = v },
        )
    }

    fun pdf(path: String) = platform.pdf(path)

    /** The app is on screen: what it polls for itself (copies moving) waits while it is not. */
    var foreground by mutableStateOf(true)

    /** A page a notification asks to open: "server", "downloads" or "photos". */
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

    /** The server has books for this account: their tab shows. */
    var hasBooks by mutableStateOf(false)

    /** "Réessayer" was pressed on a page that could not load: what the app knows of the server is read again. */
    var retried by mutableStateOf(0)

    /** The server has channels for this account: the live tab shows. */
    var hasLive by mutableStateOf(false)

    /** A newer version of the app on the server (step 9). */
    val updates = AppUpdates(platform.installer)

    val device get() = DeviceInfo(name = platform.deviceName, client = platform.client, client_version = platform.clientVersion)

    fun connect(url: String) {
        // Another server: the key pinned for the one before means nothing for it (audit V1, 6.6).
        if (originOf(url) != server?.let { originOf(it) }) platform.settings[ServerPin.KEY] = null
        platform.settings[SERVER] = url
        platform.settings[SECURE] = null
        server = url
        askAgain()
    }

    /**
     * The server at the saved address did not prove it holds the key pinned at the first connection (audit V1, 6.6):
     * nothing more is sent to it, and the app says so until the person chooses (try again, sign in anew, another server).
     */
    var changed by mutableStateOf(false)

    /** Tries the saved address again: the next request checks the server anew. */
    fun recheck() {
        changed = false
        askAgain()
    }

    /**
     * The person accepts the server now at this address (reinstalled, its key renewed): signed out, the old key
     * forgotten; the next contact pins the new one, and the password is typed again.
     */
    fun trustAnew() {
        signOut() // the server at the address is not told: [changed] still holds
        platform.settings[ServerPin.KEY] = null
        platform.settings[SECURE] = null
        changed = false
        askAgain()
    }

    /** The HTTPS address the person left, with their agreement, for a plain HTTP one: gone back to once it answers. */
    val secure: String? get() = platform.settings[SECURE]

    /**
     * The plain HTTP address where the pinned server's proof was given, waiting for the person's answer; null when
     * nothing is asked. The proof does not tell the server from a device relaying to it (audit of December 2026, D1).
     */
    var offered by mutableStateOf<String?>(null)
        private set

    /** The person said no: not asked again before another network, another try or another start. */
    private var refused = false

    /**
     * The pinned server answered, proof checked, at a new address on the local network (its announcement carries its
     * fingerprint): the session, the device's secret and the pin follow it there. Not from a server known over HTTPS to
     * a plain HTTP address, unless the person [agreed]: it is then [offered], nothing moves, and this is false.
     */
    fun moved(to: String, agreed: Boolean = false): Boolean {
        val from = server ?: return false
        val https = from.takeIf(::isHttps) ?: secure
        if (https != null && !isHttps(to) && !agreed) {
            if (!refused) offered = to
            return false
        }
        val was = secretKey(from)
        val now = secretKey(to)
        if (was != null && now != null && was != now) {
            platform.settings[was]?.let { platform.settings[now] = it }
            platform.settings[was] = null
        }
        ServerPin.read(platform.settings, from)?.let { ServerPin.write(platform.settings, to, it) }
        platform.settings[SERVER] = to
        platform.settings[SECURE] = https.takeIf { !isHttps(to) }
        server = to
        background.launch { runCatching { shelf.follow(from, to) } }
        // Only when something of a book is kept here.
        if (platform.settings[BOOK_PLACES] != null || platform.settings[BOOK_SHELF] != null) {
            books.scope.launch { books.places.follow(from, to); books.shelf.follow(from, to) }
        }
        offered = null
        return true
    }

    /** The person agrees to the [offered] address. The server proves itself there again before anything is sent. */
    fun agreeToMove() {
        val to = offered ?: return
        moved(to, agreed = true)
        changed = false
        retried++
    }

    /** The person keeps the HTTPS address. */
    fun refuseToMove() {
        offered = null
        refused = true
    }

    /** The question no longer stands: the server answers at its address again. */
    fun stopAsking() {
        offered = null
    }

    /** Another network, or another try: a question asked before says nothing of this one. */
    fun askAgain() {
        offered = null
        refused = false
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
        // The music goes on in the background, with the system's controls: it ends with the account.
        platform.music?.stop()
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
        // Never to a server that is not the pinned one (audit V1, 6.6): it would receive the token being given up.
        if (s != null && t != null && !changed) {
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
        if (dropCopies && s != null) {
            background.launch { runCatching { shelf.drop(s) } }
            books.scope.launch { books.places.drop(s); books.shelf.drop(s) }
        }
        platform.settings[SERVER] = null
        platform.settings[SECURE] = null
        platform.settings[ServerPin.KEY] = null
        server = null
        changed = false
        askAgain()
    }

    private companion object {
        const val SERVER = "server"
        const val SECURE = "secure_server"
        const val TOKEN = "token"
        const val DEVICE_SECRET = "device_secret"
        const val ACCOUNT_ID = "account_id"
        const val SHELF = "offline_shelf"
        const val BOOK_PLACES = "books_places"
        const val BOOK_SHELF = "books_shelf"

        /** The name modules know this app by, for their screens; the device keeps its own (platform.client). */
        const val SURFACES_CLIENT = "mobile"
    }
}

/**
 * The key a server proved it holds at the first contact (audit V1, 6.6), kept with the address it was pinned for: a
 * key pinned for another address is no pin for this one. Public, so kept in clear like the address itself.
 */
object ServerPin {
    const val KEY = "server_key"

    fun read(settings: Settings, server: String): String? {
        val stored = settings[KEY] ?: return null
        val origin = originOf(server) ?: return null
        return stored.substringAfter(' ').takeIf { stored.substringBefore(' ') == origin && ' ' in stored }
    }

    fun write(settings: Settings, server: String, key: String) {
        settings[KEY] = originOf(server)?.let { "$it $key" }
    }
}
