package dev.protoflix.mobile.android

import dev.protoflix.core.away.AwayRoute
import dev.protoflix.mobile.ServerPin
import android.app.Activity
import android.app.Application
import android.content.Context
import android.os.Build
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.disk.DiskCache
import coil3.memory.MemoryCache
import coil3.network.CacheStrategy
import coil3.network.NetworkRequest
import coil3.network.NetworkResponse
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.Options
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.update.InstallSource
import dev.protoflix.core.api.originOf
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ServerSearch
import dev.protoflix.core.offline.Keeper
import dev.protoflix.core.playback.DeviceCaps
import dev.protoflix.core.playback.SlowFormats
import dev.protoflix.core.playback.Media3Player
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.mobile.AppInstaller
import dev.protoflix.mobile.Platform
import dev.protoflix.mobile.music.MusicPlayer
import dev.protoflix.mobile.Session
import dev.protoflix.mobile.Settings
import okhttp3.OkHttpClient
import okio.Path.Companion.toOkioPath
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.android.gms.common.moduleinstall.ModuleInstall
import com.google.android.gms.common.moduleinstall.ModuleInstallRequest
import com.google.android.gms.tasks.Task
import com.google.mlkit.common.MlKitException
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import dev.protoflix.mobile.ScannerUnavailable
import androidx.compose.ui.graphics.asImageBitmap
import kotlinx.coroutines.suspendCancellableCoroutine
import java.lang.ref.WeakReference
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * Coil keeps any answer on disk, a 404 too: an album that got its cover later (a YouTube song the module mended)
 * stayed without it until the cache was emptied. Only images are kept; a failure kept by an older version is asked
 * again. The same as the TV's (787dfb8).
 */
private object ImagesOnly : CacheStrategy {
    private fun ok(code: Int) = code in 200..299 || code == 304

    override suspend fun read(cacheResponse: NetworkResponse, networkRequest: NetworkRequest, options: Options): CacheStrategy.ReadResult =
        if (ok(cacheResponse.code)) CacheStrategy.DEFAULT.read(cacheResponse, networkRequest, options) else CacheStrategy.ReadResult(networkRequest)

    override suspend fun write(cacheResponse: NetworkResponse?, networkRequest: NetworkRequest, networkResponse: NetworkResponse, options: Options): CacheStrategy.WriteResult =
        if (ok(networkResponse.code)) CacheStrategy.DEFAULT.write(cacheResponse, networkRequest, networkResponse, options) else CacheStrategy.WriteResult.DISABLED
}

/** What the server said of its meeting point (ADR 0067): `host:port`, or off. */
private const val AWAY_MEET = "away_meet"

class MobileApp : Application(), SingletonImageLoader.Factory {
    override fun onCreate() {
        super.onCreate()
        // FFmpeg's sound decoder starts this class in its isolated process, which has no storage: nothing app-wide there.
        if (dev.protoflix.core.playback.IsolatedProcess.current()) return
        // A crash is kept on the phone and handed to the server at the next start (ADR 0053).
        dev.protoflix.core.api.CrashNote.install(this, "mobile", BuildConfig.VERSION_NAME)
        // A new network may put another device at the saved address: the server proves itself again there.
        gate.watch()
    }

    /** The client without the gate: what asks a server to prove who it is. */
    private val bare: OkHttpClient by lazy {
        OkHttpClient.Builder()
            // At home directly, away through the boxes (ADR 0067): the same addresses either way.
            .socketFactory(away.socketFactory)
            .dns(away.dns)
            .connectTimeout(6, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .retryOnConnectionFailure(true)
            .build()
    }

    /**
     * The way to the saved server (ADR 0067): directly, or through the boxes by the meeting point, with the key pinned
     * at the first contact and this device's secret. Another network chooses again; the pooled connections then go.
     */
    val away: AwayRoute by lazy {
        AwayRoute(
            this,
            server = { platform.settings["server"] },
            pinnedKey = { platform.settings["server"]?.let { ServerPin.read(platform.settings, it) } },
            deviceSecret = { platform.settings["server"]?.let { session.deviceSecret(it) } },
            loadMeet = { platform.settings[AWAY_MEET] },
            saveMeet = { platform.settings[AWAY_MEET] = it },
        ).also { route -> route.onReset = { runCatching { bare.connectionPool.evictAll() } } }
    }

    /** Holds what goes to the saved server until it proved it holds its pinned key (audit V1, 6.6). */
    private val gate: ServerGate by lazy { ServerGate(this, { platform.settings }, { session }, bare) }

    /** One client for the app: API, images and media share its connections, behind the gate. */
    val http: OkHttpClient by lazy { gate.install(bare.newBuilder()) }
    val platform: Platform by lazy { AndroidPlatform(this, http, authed) { away } }

    /**
     * The session's token on every request to the session's own server, never another host: images, and what the player
     * reads outside the films' tokened addresses (live TV's streams, the box's recordings).
     */
    internal val authed: OkHttpClient by lazy {
        http.newBuilder()
            .addInterceptor { chain ->
                val token = session.token
                val request = chain.request()
                val server = session.server?.let { originOf(it) }
                val own = server != null && originOf(request.url.toString()) == server
                chain.proceed(if (token != null && own) request.newBuilder().header("Authorization", "Bearer $token").build() else request)
            }
            .build()
    }

    /** The activity on screen, for what must start from one (the QR scanner). */
    var activity: WeakReference<Activity> = WeakReference(null)
    val session: Session by lazy { Session(platform) }

    /** The backup of the phone's photos: one for the app, its job and its screen share it. */
    val photos: AndroidPhotoBackups by lazy { AndroidPhotoBackups(this) }

    override fun newImageLoader(context: PlatformContext): ImageLoader {
        // Images need the session's token: only those of the session's own server get it, never another host.
        val images = authed
        return ImageLoader.Builder(context)
            .components { add(OkHttpNetworkFetcherFactory(callFactory = { images }, cacheStrategy = { ImagesOnly })) }
            .memoryCache { MemoryCache.Builder().maxSizePercent(context, 0.2).build() }
            .diskCache { DiskCache.Builder().directory(cacheDir.resolve("images").toOkioPath()).maxSizeBytes(200L * 1024 * 1024).build() }
            .build()
    }
}

private class AndroidPlatform(
    private val context: Context,
    private val okHttp: OkHttpClient,
    private val media: OkHttpClient,
    private val away: () -> AwayRoute,
) : Platform {
    override val http: Http = OkHttpTransport(okHttp)

    override val connection get() = away().path

    override suspend fun learnAway(api: dev.protoflix.core.api.Api) = away().refresh(api)

    private val prefs = context.getSharedPreferences("protoflix", Context.MODE_PRIVATE)

    // The session token and the device secret sealed with a key of Android's Keystore.
    override val settings: Settings = SealedSettings(prefs)

    override val deviceName: String = listOf(Build.MANUFACTURER.replaceFirstChar { it.uppercase() }, Build.MODEL)
        .distinct().joinToString(" ").trim()

    override val client = "android-mobile"
    override val clientVersion: String = BuildConfig.VERSION_NAME
    override val clientCommit: String = BuildConfig.COMMIT

    override fun findServers(onFound: (FoundServer) -> Unit): () -> Unit {
        val search = ServerSearch(context, onFound)
        search.start()
        return search::stop
    }

    override fun share(text: String) {
        val send = android.content.Intent(android.content.Intent.ACTION_SEND).setType("text/plain").putExtra(android.content.Intent.EXTRA_TEXT, text)
        context.startActivity(android.content.Intent.createChooser(send, null).addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    // Asked of the decoders once: the answer does not change while the app runs.
    // What real playback showed too slow for the app's own decoder lowers the declaration from then on (ADR 0042).
    private val slowFormats by lazy { SlowFormats(context) }
    private val caps by lazy { DeviceCaps.detect(context, softwareVideo = true, slow = slowFormats) }

    override fun newPlayer(): MediaPlayer = Media3Player(context, media, slow = slowFormats)

    override val casting: dev.protoflix.mobile.cast.Casting by lazy { dev.protoflix.mobile.android.cast.AndroidCasting(context) }

    override val keeper: Keeper = AndroidKeeper(context) { dev.protoflix.mobile.screens.OfflineChoices(settings).wifiOnly }

    // Out of the system's backups: the server has them.
    override val books by lazy { dev.protoflix.core.books.AndroidBookDisk(java.io.File(context.noBackupFilesDir, "books")) }

    override fun pdf(path: String) = dev.protoflix.mobile.books.androidPdf(context, path)

    // Installed by the Play Store, the app is the store's to update: no offer from the server (ADR 0063).
    override val installer: AppInstaller? = if (InstallSource.byStore(context)) null else AndroidInstaller(context)

    override val photos get() = (context as MobileApp).photos

    override val music: MusicPlayer by lazy { AndroidMusic(context, media) { caps.declare(PROFILE, emptySet()) } }

    override fun capabilities(withoutCodecs: Set<String>): Capabilities = caps.declare(PROFILE, withoutCodecs)

    override fun castNotice(n: dev.protoflix.mobile.remote.CastNotice?) = CastNotification.show(context, n)

    override fun signedOut() {
        CastNotification.show(context, null)
        NotificationCheck.cancel(context)
        (context as MobileApp).photos.stop()
        Push.forget(context)
        // The home screen's « Reprendre » no longer shows the account's titles.
        ResumeWidget.update(context)
    }

    override fun languageName(code: String): String? {
        val locale = java.util.Locale.getDefault()
        val name = java.util.Locale.forLanguageTag(code).getDisplayLanguage(locale)
        return name.takeIf { it.isNotBlank() && it != code }?.replaceFirstChar { it.uppercase(locale) }
    }

    override fun licenses(): List<Pair<String, String>> = runCatching {
        context.assets.list("licenses").orEmpty().sorted().map { name ->
            name.removeSuffix(".txt") to context.assets.open("licenses/$name").bufferedReader().use { it.readText() }
        }
    }.getOrDefault(emptyList())

    override val language: String get() = java.util.Locale.getDefault().language.ifBlank { "en" }

    override fun utcOffsetMinutes(): Int = java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60_000

    override fun newDownload(name: String, mime: String) = dev.protoflix.mobile.android.newDownload(context, name, mime)

    override fun qrCode(text: String): androidx.compose.ui.graphics.ImageBitmap {
        val hints = mapOf(com.google.zxing.EncodeHintType.MARGIN to 0, com.google.zxing.EncodeHintType.ERROR_CORRECTION to com.google.zxing.qrcode.decoder.ErrorCorrectionLevel.M)
        val m = com.google.zxing.qrcode.QRCodeWriter().encode(text, com.google.zxing.BarcodeFormat.QR_CODE, 0, 0, hints)
        val pixels = IntArray(m.width * m.height) { i -> if (m[i % m.width, i / m.width]) android.graphics.Color.BLACK else android.graphics.Color.WHITE }
        val bitmap = android.graphics.Bitmap.createBitmap(pixels, m.width, m.height, android.graphics.Bitmap.Config.RGB_565)
        return bitmap.asImageBitmap()
    }

    override val scanQrCode: suspend () -> String? = scan@{
        if (GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(context) != ConnectionResult.SUCCESS) throw ScannerUnavailable()
        val from = (context as MobileApp).activity.get() ?: context
        val scanner = GmsBarcodeScanning.getClient(from, GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build())
        try {
            // The scanner is a module of Play services, fetched the first time: wait for it rather than fail.
            ModuleInstall.getClient(context).installModules(ModuleInstallRequest.newBuilder().addApi(scanner).build()).await()
        } catch (e: Exception) {
            throw ScannerUnavailable(e)
        }
        try {
            scanner.startScan().await()?.rawValue
        } catch (e: MlKitException) {
            // Put away by its own close button: an error code, not a cancelled task.
            when (e.errorCode) {
                MlKitException.CODE_SCANNER_CANCELLED -> null
                MlKitException.CODE_SCANNER_UNAVAILABLE, MlKitException.CODE_SCANNER_GOOGLE_PLAY_SERVICES_VERSION_TOO_OLD -> throw ScannerUnavailable(e)
                else -> throw e
            }
        }
    }

    private companion object {
        /** The server profile this app plays under (server/internal/playback/profiles.go). */
        const val PROFILE = "android-mobile@1"
    }
}

/** A task of Play services, awaited; null when it is cancelled (the scanner put away). */
private suspend fun <T> Task<T>.await(): T? = suspendCancellableCoroutine { cont ->
    addOnSuccessListener { cont.resume(it) }
    addOnCanceledListener { cont.resume(null) }
    addOnFailureListener { cont.resumeWithException(it) }
}
