package dev.protoflix.tv

import dev.protoflix.tv.data.WatchNext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import android.app.Application
import android.content.Context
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
import coil3.request.CachePolicy
import dev.protoflix.tv.data.ServerGuard
import dev.protoflix.tv.data.Session
import dev.protoflix.tv.data.SharedHttp
import dev.protoflix.tv.data.Away
import dev.protoflix.core.away.AwayRoute
import dev.protoflix.core.books.AndroidBookDisk
import dev.protoflix.core.books.BookRoom
import dev.protoflix.core.books.BookShelf
import dev.protoflix.core.books.Places
import dev.protoflix.tv.data.Store
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okio.Path.Companion.toOkioPath

class ProtoFlixApp : Application(), SingletonImageLoader.Factory {
    val store by lazy { Store(this) }
    val session by lazy { Session(store).also { it.onSignedOut = { background.launch { WatchNext.clear(this@ProtoFlixApp) } } } }
    /** The books: where one stands in each, and what waits to be told to the server (ADR 0073). */
    val books by lazy {
        BookRoom(
            Places({ store.read("books_places") }, { store.write("books_places", it) }, System::currentTimeMillis),
            // The PDFs opened lately stay on the TV, out of Android's backups.
            BookShelf({ store.read("books_shelf") }, { store.write("books_shelf", it) }, AndroidBookDisk(noBackupFilesDir.resolve("books"))),
            CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),
            api = { session.api.takeIf { session.token != null } }, account = { session.account?.id }, server = { session.server },
            now = System::currentTimeMillis, offsetMs = { java.util.TimeZone.getDefault().getOffset(it).toLong() }, load = store::read, save = store::write,
        ).also { room ->
            session.onMoved = { from, to -> room.scope.launch { room.places.follow(from, to); room.shelf.follow(from, to) } }
            session.onForgotten = { server -> room.scope.launch { room.places.drop(server); room.shelf.drop(server) } }
        }
    }
    private val background = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** The remembered server's key, checked before anything is sent to it (audit V1, 6.6). */
    val guard by lazy {
        ServerGuard(this, session, store, background).also { g ->
            session.onServerChosen = { g.recheck() }
            session.onSignedIn = { g.signedIn(); learnAway() }
        }
    }

    override fun onCreate() {
        super.onCreate()
        // FFmpeg's sound decoder starts this class in its isolated process, which has no storage: nothing app-wide there.
        if (dev.protoflix.core.playback.IsolatedProcess.current()) return
        // A crash is kept on the TV and handed to the server at the next start (ADR 0053).
        dev.protoflix.core.api.CrashNote.install(this, "tv", BuildConfig.VERSION_NAME)
        // At home directly, away through the boxes by the meeting point (ADR 0067): the same addresses either way.
        Away = AwayRoute(
            this,
            server = { store.server },
            pinnedKey = { store.server?.let { store.pinnedKey(it) } },
            deviceSecret = { store.deviceSecret },
            loadMeet = { store.awayMeet },
            saveMeet = { store.awayMeet = it },
        ).also { it.onReset = { runCatching { SharedHttp.connectionPool.evictAll() } } }
        guard.watchNetwork()
        guard.recheck()
        learnAway()
    }

    /** Whether the TV can come home through the boxes, asked at each start and sign-in (ADR 0067). */
    private fun learnAway() {
        background.launch {
            val api = session.api ?: return@launch
            if (session.token != null) Away?.refresh(api)
        }
    }

    /** Brings the home screen's row up to date, once the server has had time to save what just happened. */
    fun syncWatchNext(delayMs: Long = 0) {
        val api = session.api ?: return
        val base = session.server ?: return
        background.launch {
            delay(delayMs)
            WatchNext.sync(this@ProtoFlixApp, api, base)
        }
    }

    override fun newImageLoader(context: PlatformContext): ImageLoader {
        // Images need the session's token; the media URLs carry their own and never come through here.
        val http = SharedHttp.newBuilder()
            .addInterceptor { chain ->
                val request = chain.request()
                // Only to the server: YouTube Music's covers come straight from Google (ADR 0051), and must not carry it.
                // Its whole origin, scheme included: an http:// address on the server's host must not get the token in clear.
                val ours = session.server?.toHttpUrlOrNull()?.let {
                    it.scheme == request.url.scheme && it.host == request.url.host && it.port == request.url.port
                } == true
                // Not before the server proved its key (audit V1, 6.6): the request waits for it, or fails.
                val token = if (ours) session.server?.let { session.bearer(it) } else null
                chain.proceed(if (token != null && ours) request.newBuilder().header("Authorization", "Bearer $token").build() else request)
            }
            .build()
        return ImageLoader.Builder(context)
            .components { add(OkHttpNetworkFetcherFactory(callFactory = { http }, cacheStrategy = { ImagesOnly })) }
            .memoryCache {
                // A share of the heap Android gives the app, at most 56 MB: on a small TV it competes with the player.
                MemoryCache.Builder().maxSizeBytes(dev.protoflix.core.playback.MemoryBudget.imageCacheBytes(context)).build()
            }
            .diskCache {
                DiskCache.Builder().directory(context.cacheDir.resolve("art").toOkioPath()).maxSizeBytes(200L * 1024 * 1024).build()
            }
            .networkCachePolicy(CachePolicy.ENABLED)
            .build()
    }
}

/**
 * Coil keeps any answer on disk, a 404 too: an album that got its picture later stayed without it until the cache
 * was emptied (2026-11-28). Only images are kept; a failure kept by an older version is asked again.
 */
private object ImagesOnly : CacheStrategy {
    private fun ok(code: Int) = code in 200..299 || code == 304

    override suspend fun read(cacheResponse: NetworkResponse, networkRequest: NetworkRequest, options: Options): CacheStrategy.ReadResult =
        if (ok(cacheResponse.code)) CacheStrategy.DEFAULT.read(cacheResponse, networkRequest, options) else CacheStrategy.ReadResult(networkRequest)

    override suspend fun write(cacheResponse: NetworkResponse?, networkRequest: NetworkRequest, networkResponse: NetworkResponse, options: Options): CacheStrategy.WriteResult =
        if (ok(networkResponse.code)) CacheStrategy.DEFAULT.write(cacheResponse, networkRequest, networkResponse, options) else CacheStrategy.WriteResult.DISABLED
}

val Context.app: ProtoFlixApp get() = applicationContext as ProtoFlixApp
