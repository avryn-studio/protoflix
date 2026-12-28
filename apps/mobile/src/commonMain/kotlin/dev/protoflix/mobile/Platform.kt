package dev.protoflix.mobile

import androidx.compose.runtime.staticCompositionLocalOf
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.Http
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.offline.Keeper
import dev.protoflix.mobile.music.MusicPlayer
import dev.protoflix.core.playback.MediaPlayer

/** What only the platform can give the shared screens. Android: `AndroidPlatform`; iOS: to come (ADR 0033, step 8). */
interface Platform {
    /** The transport of the API client. */
    val http: Http

    /** Small values kept on the device: the server, the session, the device secret. */
    val settings: Settings

    /** The name the server shows in the account's devices: "Google Pixel 8". */
    val deviceName: String

    /** The name the server knows this app by, and its version. */
    val client: String
    val clientVersion: String

    /** The commit the app was built from ("-dirty" when the tree had changes), shown under the account panel. */
    val clientCommit: String get() = ""

    /** Servers announced on the local network until the returned function is called; [onFound] on the main thread. */
    fun findServers(onFound: (FoundServer) -> Unit): () -> Unit

    /** A new player for one playback; [Playback] releases it. */
    fun newPlayer(): MediaPlayer

    /** Sending a film to a Cast receiver of the network; null where the platform cannot. */
    val casting: dev.protoflix.mobile.cast.Casting? get() = null

    /** What this phone drives on a TV, kept at hand outside the app; null takes it away. */
    fun castNotice(n: dev.protoflix.mobile.remote.CastNotice?) {}

    /** The music that plays in the background, with the system's controls; null where the platform has none yet. */
    val music: MusicPlayer?

    /** Installs a newer version of the app from the server (step 9); null where the platform's store does it. */
    val installer: AppInstaller?

    /** Copies the phone's new photos to the account's own space; null where the platform cannot yet (iOS). */
    val photos: PhotoBackups? get() = null

    /** Keeps files on the device for offline copies: Android's download manager. */
    val keeper: Keeper

    /** The app's own folder for the books kept to be read without a network. */
    val books: dev.protoflix.core.books.BookDisk

    /** Opens a PDF of the device; null where the platform draws none yet (iOS). */
    fun pdf(path: String): dev.protoflix.mobile.books.PdfFile? = null

    /** Hands [text] to the system's share sheet: an invitation sent by message, mail… */
    fun share(text: String)

    /** The licence texts the app carries (assets/licenses), by file name: FFmpeg's, when it carries its decoders. */
    fun licenses(): List<Pair<String, String>>

    /** A language's name in the device's language ("Anglais" for "en"); null for an unknown code. */
    fun languageName(code: String): String?

    /** The device's language, as the subtitle search takes it: "fr". */
    val language: String

    /** What this device plays, under the app's server profile, without [withoutCodecs] (decoders that failed). */
    fun capabilities(withoutCodecs: Set<String>): Capabilities

    /** The person signed out: the platform stops what it did for the account (periodic checks, push). */
    fun signedOut() {}

    /** Where the connection to the server goes, at home or through the boxes (ADR 0067); null where not known. */
    val connection: kotlinx.coroutines.flow.StateFlow<dev.protoflix.core.away.ConnectionPath>? get() = null

    /** Learns from the server whether the phone can come home through the boxes (ADR 0067), once signed in. */
    suspend fun learnAway(api: dev.protoflix.core.api.Api) {}

    /**
     * Reads a QR code with the system's scanner and gives its text, null when put away. Null itself where there is no
     * scanner to call (iOS until step 8): the screens then do not offer it.
     */
    val scanQrCode: (suspend () -> String?)? get() = null

    /** [text] as a QR code, black on white, one pixel per module; null where the platform draws none. */
    fun qrCode(text: String): androidx.compose.ui.graphics.ImageBitmap? = null

    /** How many minutes east of UTC the device's clock is now: the music's daily mixes change at its midnight. */
    fun utcOffsetMinutes(): Int = 0

    /**
     * A new file named [name] in the device's Downloads, for what the person asked to keep there (the account's
     * archive, audit V1 7.6); null where the platform cannot write one.
     */
    fun newDownload(name: String, mime: String): SavedFile? = null
}

/** A file being written where the person keeps their files: [done] shows it to them, [drop] erases it. */
interface SavedFile {
    fun write(bytes: ByteArray, count: Int)

    /** Finished: the file appears; the name it got (the system may add a number to keep an older one). */
    fun done(): String

    fun drop()
}

/** The platform has a scanner, but this device cannot run it (no Google Play services, say). */
class ScannerUnavailable(cause: Throwable? = null) : Exception(cause)

val LocalPlatform = staticCompositionLocalOf<Platform> { error("no platform") }

interface Settings {
    operator fun get(key: String): String?
    operator fun set(key: String, value: String?)
}
