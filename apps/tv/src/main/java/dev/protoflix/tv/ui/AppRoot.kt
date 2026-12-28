package dev.protoflix.tv.ui

import dev.protoflix.tv.ui.player.MusicPlayback
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.KeyEventType
import dev.protoflix.tv.ui.saver.SaverScreen
import dev.protoflix.tv.ui.saver.Saver
import android.content.res.Configuration
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.api.ApiError
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.data.AppUpdate
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.data.Trust
import dev.protoflix.tv.ui.design.BrandMark
import dev.protoflix.tv.ui.design.Effects
import dev.protoflix.tv.ui.design.EffectsPolicy
import dev.protoflix.tv.ui.design.EffectsPreset
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.player.ClipPlayerScreen
import dev.protoflix.tv.ui.player.LivePlayerScreen
import dev.protoflix.tv.ui.player.PlayerScreen
import dev.protoflix.tv.ui.screens.AlbumScreen
import dev.protoflix.tv.ui.screens.ArtistScreen
import dev.protoflix.tv.ui.screens.YouTubeLinkScreen
import dev.protoflix.tv.ui.screens.YouTubePageScreen
import dev.protoflix.tv.ui.screens.YouTubeScreen
import dev.protoflix.tv.ui.screens.YouTubeSearchScreen
import dev.protoflix.tv.ui.screens.BrowseScreen
import dev.protoflix.tv.ui.screens.PlainHttpScreen
import dev.protoflix.tv.ui.screens.ServerChangedScreen
import dev.protoflix.tv.ui.screens.ConnectScreen
import dev.protoflix.tv.ui.screens.HomeScreen
import dev.protoflix.tv.ui.screens.LiveScreen
import dev.protoflix.tv.ui.screens.LoginScreen
import dev.protoflix.tv.ui.screens.MusicPlayerScreen
import dev.protoflix.tv.ui.screens.MusicScreen
import dev.protoflix.tv.ui.screens.MyLibraryScreen
import dev.protoflix.tv.ui.screens.MyListScreen
import dev.protoflix.tv.ui.screens.PersonScreen
import dev.protoflix.tv.ui.screens.PhotoViewerScreen
import dev.protoflix.tv.ui.screens.SearchScreen
import dev.protoflix.tv.ui.screens.SettingsScreen
import dev.protoflix.tv.ui.screens.TitleScreen
import dev.protoflix.tv.ui.surfaces.SurfacePageScreen
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull
import java.util.Locale

/** The look the owner chose, live: changing a setting restyles the app at once. */
class Look(private val context: android.content.Context) {
    private val store = context.app.store
    var preset by mutableStateOf(store.preset)
        private set
    var custom by mutableStateOf(store.customEffects)
        private set
    var showPerf by mutableStateOf(store.showPerf)
        private set

    val effects: Effects get() = EffectsPolicy.of(preset, custom, context)

    fun choose(p: EffectsPreset) { preset = p; store.preset = p }

    fun edit(change: (Effects) -> Effects) {
        val next = change(effects)
        custom = next
        store.customEffects = next
        choose(EffectsPreset.Custom)
    }

    fun perf(on: Boolean) { showPerf = on; store.showPerf = on }
}

val LocalLook = androidx.compose.runtime.staticCompositionLocalOf<Look> { error("no look") }

/** A screen asked for from outside the app, waiting for a signed-in session. */
object DeepLinks {
    var pending by mutableStateOf<Screen.Player?>(null)
}

@Composable
fun AppRoot() {
    val context = LocalContext.current
    val configuration = LocalConfiguration.current
    // Found from LocalContext by default: the account's localized context below is no Activity, and finish() was
    // never called, so the double Back to leave did nothing (2026-11-10).
    val activity = LocalActivity.current
    val look = remember { Look(context) }
    val session = context.app.session
    val nav = remember { Nav().apply { musicOn = { dev.protoflix.tv.ui.player.MusicPlayback.active } } }
    val guard = context.app.guard

    // The whole app is drawn in 1920×1080 units: a value in the code is a pixel of a Full HD picture,
    // whatever the set reports (Full HD, 4K, or a density its maker picked).
    val metrics = context.resources.displayMetrics
    val density = Density(metrics.widthPixels / 1920f, 1f)

    // The account's language, as on the web; the system's until it is known.
    val locale = session.account?.locale?.takeIf { it.isNotBlank() }
    val localized = remember(locale) {
        if (locale == null) context
        else context.createConfigurationContext(Configuration(configuration).apply { setLocale(Locale.forLanguageTag(locale)) })
    }

    CompositionLocalProvider(
        LocalDensity provides density,
        LocalContext provides localized,
        LocalActivity provides activity,
        LocalConfiguration provides localized.resources.configuration,
        // The account's language for what reads resources through Compose too (lint's LocalContextGetResourceValueCall).
        LocalResources provides localized.resources,
        LocalEffects provides look.effects,
        LocalLook provides look,
        LocalSession provides session,
        LocalNav provides nav,
        LocalServerBase provides (session.server ?: ""),
    ) {
        Box(Modifier.fillMaxSize().background(Tok.Bg)) {
            when {
                session.server == null -> ConnectScreen()
                // Known over HTTPS, found only over plain HTTP: the viewer chooses, nothing is sent meanwhile.
                session.offered != null -> PlainHttpScreen()
                // Another key at the address (audit V1, 6.6): nothing is sent, the viewer chooses.
                guard.trust == Trust.Changed -> ServerChangedScreen()
                session.token == null -> LoginScreen()
                // The first check of this run, a few tens of ms: the home screen does not ask for its rows before it.
                !guard.settled -> Unit
                // Keyed on the address: a server followed to a new one (ServerGuard) is asked there from scratch.
                else -> androidx.compose.runtime.key(session.server) { Signed() }
            }
            // Signing in, its codes, the private space and what was opened from it stay out of captures.
            if (session.token == null || nav.stack.any { it.screen == Screen.MyLibrary || it.screen is Screen.Photo }) SecureWindow()
            if (look.showPerf) PerfOverlay(Modifier.align(Alignment.TopEnd).padding(top = 16.dp, end = 24.dp))
        }
    }
}

@Composable
private fun Signed() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val activity = LocalActivity.current
    val context = LocalContext.current

    // The stored session is checked once; an expired one returns to sign-in, a server down stays here and says so.
    LaunchedEffect(session.token) {
        val api = session.api ?: return@LaunchedEffect
        try {
            session.account = api.me()
            // The crash the last run left, if any, for the admin (ADR 0053).
            dev.protoflix.core.api.CrashNote.sendPending(context, api)
        } catch (e: ApiError) {
            if (e.status == 401) { Replies.clear(); session.signedOut(); nav.reset() }
        } catch (_: Exception) {
        }
    }

    // The server's modules, at start and each minute in front: one turned on or off shows or hides its pages,
    // and what the rail knew of the server is asked again.
    val lifecycle = androidx.lifecycle.compose.LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(session.token) {
        val api = session.api ?: return@LaunchedEffect
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.RESUMED) {
            while (true) {
                if (ServerModules.refresh(api)) Presence.clear()
                // What the modules show on this TV (ADR 0030): asked with the modules, so a surface turned on comes within the minute.
                ModuleSurfaces.refresh(api)
                delay(60_000)
            }
        }
    }

    // A program of the home screen's row: straight to the film, with the home page behind it.
    val link = DeepLinks.pending
    LaunchedEffect(link) {
        if (link != null) {
            DeepLinks.pending = null
            // An episode of the row stands for its series: the server says which one comes next now.
            val seriesNext = link.parentId?.let { parent ->
                runCatching { withTimeoutOrNull(5_000) { session.api?.detail(parent)?.next_episode_id } }.getOrNull()
            }
            nav.reset()
            nav.push(dev.protoflix.tv.data.rowTarget(link, seriesNext))
        }
    }
    LaunchedEffect(session.token) { context.app.syncWatchNext() }
    // What was read while the server could not be reached is told to it.
    LaunchedEffect(session.token, session.account?.id) {
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.RESUMED) { context.app.books.sync() }
    }
    // The account's music on this TV (ADR 0057): what another device sends here plays, even with nothing playing.
    LaunchedEffect(session.token, session.account?.id) {
        val api = session.api
        val account = session.account?.id
        if (session.token == null || api == null || account == null) {
            MusicPlayback.stopListening()
            return@LaunchedEffect
        }
        if (dev.protoflix.core.api.ServerQueue.keepsQueues(api, "${session.server}|$account")) MusicPlayback.standby(context, api)
    }
    // Whether the server carries a newer app: at start, then twice a day while the app is in front (audit V1, zone 13).
    LaunchedEffect(session.token) {
        val api = session.api ?: return@LaunchedEffect
        var checked = 0L
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.RESUMED) {
            while (true) {
                val wait = checked + UPDATE_EVERY_MS - System.currentTimeMillis()
                if (wait > 0) delay(wait)
                AppUpdate.check(api, context)
                checked = System.currentTimeMillis()
            }
        }
    }

    // The screen saver (ADR 0043): after the module's idle_min without a key, never over a film or a channel.
    LaunchedEffect(session.token) {
        val api = session.api ?: return@LaunchedEffect
        Saver.load(api)
        // Only in front: stopped, the app neither shows it nor needs Android's settings every 5 s (audit V1, zone 13).
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.RESUMED) { while (true) {
            delay(5_000)
            val idleMin = Saver.idleMinutes(context.app.store.saver, Saver.moduleOn, Saver.scene)
            val screen = nav.current.screen
            val video = screen is Screen.Player || screen is Screen.LivePlayer || screen is Screen.Clip ||
                // A page is read without a key for a while; the reader lets the screen go by itself.
                (screen is Screen.BookReader && dev.protoflix.tv.ui.books.Reading.awake)
            // Before Android's own screen saver, which would take the screen first at the same delay (seen at 5 min).
            val system = runCatching { android.provider.Settings.System.getLong(context.contentResolver, android.provider.Settings.System.SCREEN_OFF_TIMEOUT) }.getOrDefault(Long.MAX_VALUE)
            val wait = minOf(idleMin * 60_000L, system - 20_000L).coerceAtLeast(30_000L)
            if (!Saver.showing && idleMin > 0 && !video && System.currentTimeMillis() - Saver.lastKey >= wait) {
                Saver.load(api)
                Saver.showing = true
            }
        } }
    }
    LaunchedEffect(Saver.showing, session.token) {
        val api = session.api ?: return@LaunchedEffect
        // Its scene asked again only while it can be seen.
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.RESUMED) {
            while (Saver.showing) {
                // As often as the scene says, down to its 30 s (Home Assistant), at most each 5 minutes.
                delay((Saver.scene?.refresh_s ?: 60).coerceIn(30, 300) * 1000L)
                Saver.load(api)
            }
        }
    }
    // The screen saver gone, focus goes back where it was if the page lost it meanwhile.
    LaunchedEffect(Saver.showing) {
        if (!Saver.showing) {
            withFrameNanos { }
            if (!RootFocus.has) RootFocus.restore()
        }
    }

    // A channel's number typed on the remote, from any page: that channel, as on a TV. The live page and the channel
    // player read their own digits; the search and a film are left alone (a stray key would cut the film).
    var dialed by remember { mutableStateOf("") }
    // The line-up, asked for at the first digit: the chip names the channel while the viewer is still typing.
    var lineup by remember { mutableStateOf<List<dev.protoflix.core.api.Channel>?>(null) }
    LaunchedEffect(dialed.isNotEmpty()) {
        if (dialed.isNotEmpty()) runCatching { session.api?.channels() }.getOrNull()?.let { lineup = it }
    }
    LaunchedEffect(dialed) {
        if (dialed.isEmpty()) return@LaunchedEffect
        delay(dev.protoflix.tv.ui.screens.DIAL_WAIT_MS.toLong())
        val number = dialed.toIntOrNull()
        val channel = (lineup ?: runCatching { session.api?.channels() }.getOrNull())?.firstOrNull { it.number == number }
        dialed = ""
        if (channel != null) nav.push(Screen.LivePlayer(channel.id, channel.name))
    }
    val dialable = { s: Screen ->
        ServerModules.liveTv != false && s !is Screen.Player && s !is Screen.Clip && s !is Screen.LivePlayer &&
            // The live page: its strip of channels reads the digits first; from the guide, they come here.
            s != Screen.Search && s != Screen.MusicSearch && s != Screen.YouTubeSearch
    }

    var exitArmed by remember { mutableLongStateOf(0L) }
    val railOpen = remember { mutableStateOf(false) }
    val railFocus = remember { androidx.compose.ui.focus.FocusRequester() }
    val current = nav.current
    val goBack = {
        when {
            nav.back() -> Unit
            current.screen != Screen.Home -> nav.tab(Screen.Home)
            System.currentTimeMillis() - exitArmed < 2500 -> activity?.finish()
            else -> exitArmed = System.currentTimeMillis()
        }
    }
    BackHandler { goBack() }
    Box(
        // Keys for the screen saver are taken by the activity first (Saver.key).
        Modifier.fillMaxSize().onFocusChanged { RootFocus.has = it.hasFocus }
            // Back that no page, panel or rail took: Compose would spend it moving the focus out of its group, and
            // BackHandler would never hear it (the double Back to leave did nothing, 2026-11-10).
            .onKeyEvent { e ->
                val code = e.nativeKeyEvent.keyCode
                when {
                    e.key == Key.Back && e.type == KeyEventType.KeyDown -> { goBack(); true }
                    e.type == KeyEventType.KeyDown && code in android.view.KeyEvent.KEYCODE_0..android.view.KeyEvent.KEYCODE_9 && dialable(current.screen) -> {
                        dialed = (dialed + (code - android.view.KeyEvent.KEYCODE_0)).takeLast(4)
                        true
                    }
                    else -> false
                }
            },
    ) {
        RootFocus.restore = { current.focus.restore() }
        key(current) {
            CompositionLocalProvider(LocalEntry provides current, LocalFocusMemory provides current.focus, LocalRailOpen provides railOpen, LocalRailFocus provides railFocus) {
                when (val s = current.screen) {
                    Screen.Home -> HomeScreen()
                    is Screen.Browse -> BrowseScreen(s.kind, s.genre)
                    Screen.Search -> SearchScreen()
                    Screen.MusicSearch -> SearchScreen(musicOnly = true)
                    Screen.MyList -> MyListScreen()
                    Screen.Live -> LiveScreen()
                    Screen.Settings -> SettingsScreen()
                    Screen.JoinTogether -> dev.protoflix.tv.ui.player.JoinTogetherScreen()
                    is Screen.Title -> TitleScreen(s.id)
                    is Screen.Player -> PlayerScreen(s)
                    is Screen.LivePlayer -> LivePlayerScreen(s)
                    is Screen.Clip -> ClipPlayerScreen(s)
                    is Screen.Person -> PersonScreen(s)
                    is Screen.Saga -> dev.protoflix.tv.ui.screens.SagaScreen(s)
                    is Screen.Ask -> dev.protoflix.tv.ui.screens.AskScreen(s)
                    is Screen.Surface -> SurfacePageScreen(s)
                    Screen.MyLibrary -> MyLibraryScreen()
                    Screen.Music -> MusicScreen()
                    is Screen.Album -> AlbumScreen(s)
                    is Screen.MusicPlayer -> MusicPlayerScreen(s)
                    is Screen.Artist -> ArtistScreen(s)
                    Screen.YouTube -> YouTubeScreen()
                    Screen.YouTubeSearch -> YouTubeSearchScreen()
                    is Screen.YouTubePage -> YouTubePageScreen(s)
                    Screen.YouTubeLink -> YouTubeLinkScreen()
                    is Screen.Photo -> PhotoViewerScreen(s)
                    Screen.Books -> dev.protoflix.tv.ui.books.BooksScreen()
                    is Screen.Book -> dev.protoflix.tv.ui.books.BookScreen(s.id)
                    is Screen.BookReader -> dev.protoflix.tv.ui.books.BookReaderScreen(s)
                }
                if (current.screen.isTab) Rail(current.screen)
            }
        }
        if (exitArmed != 0L) ExitNotice(exitArmed) { exitArmed = 0L }
        if (dialed.isNotEmpty()) {
            dev.protoflix.tv.ui.screens.DialChip(dialed, lineup, Modifier.align(Alignment.TopEnd).padding(end = Tok.SafeX, top = 36.dp))
        }
        if (Saver.showing) {
            // Shown, it holds the screen: Android's screen saver would otherwise replace it after its own delay.
            val view = androidx.compose.ui.platform.LocalView.current
            androidx.compose.runtime.DisposableEffect(Unit) {
                view.keepScreenOn = true
                onDispose { view.keepScreenOn = false }
            }
            SaverScreen(Saver.scene, Modifier.fillMaxSize())
        }
        // What OK held on an album or a song offers, and what came of it.
        dev.protoflix.tv.ui.design.MenuHost()
        // A new version, of the app or (for its admin) of the server: a window offers it, then « Plus tard ».
        UpdatePromptHost()
        // The phone as a remote (ADR 0044): its commands, another account's request, who drives.
        dev.protoflix.tv.ui.remote.RemoteReceiver()
        // An important error on the server asks its admin whether to send the report (ADR 0053).
        dev.protoflix.tv.ui.remote.ErrorReportHost()
    }
}

@Composable
private fun ExitNotice(armed: Long, done: () -> Unit) {
    LaunchedEffect(armed) { delay(2500); done() }
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
        Box(Modifier.padding(bottom = 48.dp).clip(Tok.RPill).background(Tok.FloatBg).padding(horizontal = 32.dp, vertical = 16.dp)) {
            T(stringResource(R.string.exit_again), Type.Label)
        }
    }
}

/** Measured, never estimated: the slowest frame and the share of slow ones in the last two seconds. */
@Composable
private fun PerfOverlay(modifier: Modifier = Modifier) {
    var line by remember { mutableStateOf("") }
    LaunchedEffect(Unit) {
        var last = withFrameNanos { it }
        var windowStart = last
        var frames = 0; var slow = 0; var worst = 0L
        while (true) {
            val now = withFrameNanos { it }
            val ms = (now - last) / 1_000_000
            last = now
            frames++
            if (ms > 34) slow++
            if (ms > worst) worst = ms
            if (now - windowStart > 2_000_000_000L) {
                line = "$frames im/2 s · lentes $slow · pire $worst ms"
                windowStart = now; frames = 0; slow = 0; worst = 0
            }
        }
    }
    Box(modifier.clip(Tok.RSm).background(Tok.Surface1).padding(horizontal = 14.dp, vertical = 8.dp)) {
        T(line, Type.Numbers, Tok.TextSecondary)
    }
}

/** Whether anything in the app holds focus, and how to put it back on the current page: a key must never go nowhere. */
internal object RootFocus {
    @Volatile var has = false
    var restore: () -> Boolean = { false }
}

/** How often a TV left on asks the server for a newer app. */
private const val UPDATE_EVERY_MS = 12 * 60 * 60 * 1000L
