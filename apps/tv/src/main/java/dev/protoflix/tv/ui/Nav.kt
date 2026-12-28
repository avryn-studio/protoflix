package dev.protoflix.tv.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.MyLibrary
import dev.protoflix.core.api.Photo
import dev.protoflix.tv.data.Session
import dev.protoflix.tv.ui.design.FocusMemory
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/* A back stack small enough to read: no navigation library, one list of entries. */

sealed interface Screen {
    data object Home : Screen
    /** [genre]: opened on one genre, from the search; the rail's tab has none. */
    data class Browse(val kind: String, val genre: String? = null) : Screen
    data object Search : Screen
    /** The same keyboard, for the music alone, from its page. */
    data object MusicSearch : Screen
    data object MyList : Screen
    data object Live : Screen
    data object Settings : Screen
    /** Réglages › Lecture: a room of synced playback, joined by its code (ADR 0064). */
    data object JoinTogether : Screen
    data class Title(val id: String) : Screen
    /** [atMs]: where to start, sent by the phone (ADR 0044); else the account's resume point, or 0 with [fromStart]. */
    /** [chained]: the next episode in a row, which opens straight in, without the curtain (as on the web). */
    data class Player(val itemId: String, val parentId: String? = null, val fromStart: Boolean = false, val atMs: Long? = null, val chained: Boolean = false,
        /** Lent by the person who sent it (ADR 0044): played as them, its next episodes too. */
        val pass: String? = null) : Screen
    data class LivePlayer(val channelId: String, val name: String) : Screen
    /** A file of the server's as it is: a kept trailer, a box recording. */
    data class Clip(val url: String, val title: String? = null, val growing: Boolean = false) : Screen
    data class Person(val id: String, val name: String) : Screen
    data class Saga(val id: String, val name: String) : Screen
    /** What a search did not find here, to ask the administrator for (ADR 0071). */
    data class Ask(val query: String) : Screen
    data object MyLibrary : Screen
    /** A module's page (ADR 0030): from the rail without parameters, or opened by another of its pages. */
    data class Surface(val module: String, val name: String, val label: String, val params: Map<String, String> = emptyMap(), val itemId: String? = null) : Screen
    data object Music : Screen
    /** An album, or one of the account's playlists shown as one. */
    data class Album(val id: String, val playlist: Boolean = false) : Screen
    /** Now playing: [index] -1 shows what plays without changing it; [trackId] starts from that track. */
    /** [shuffle]: its songs in any order, from any of them. */
    data class MusicPlayer(val albumId: String, val index: Int, val playlist: Boolean = false, val trackId: String? = null, val shuffle: Boolean = false) : Screen
    data class Artist(val id: String, val name: String) : Screen
    /** YouTube Music in the music page (ADR 0051): its suggestions, its search, an album, artist or playlist of it. */
    data object YouTube : Screen
    data object YouTubeSearch : Screen
    data class YouTubePage(val id: String, val title: String) : Screen
    /** Linking the account's own YouTube account (ADR 0059). */
    data object YouTubeLink : Screen
    data class Photo(val index: Int) : Screen
    data object Books : Screen
    data class Book(val id: String) : Screen
    /** A book open. [fileId]: another of its files than the one being read; [fresh]: from the beginning. */
    data class BookReader(val id: String, val fileId: String? = null, val fresh: Boolean = false) : Screen

    val isTab get() = this is Home || (this is Browse && genre == null) || this is Search || this is MyList || this is MyLibrary || (this is Surface && params.isEmpty() && itemId == null) || this is Music || this is Books || this is Live || this is Settings
}

/** A place in the stack: it keeps its focus and its scroll while covered by the next one. */
class Entry(val screen: Screen) {
    val focus = FocusMemory()
    val memo = HashMap<String, Any?>()

    @Suppress("UNCHECKED_CAST")
    fun <T> keep(key: String, make: () -> T): T = memo.getOrPut(key) { make() } as T
}

class Nav {
    val stack = mutableStateListOf(Entry(Screen.Home))
    private val tabs = HashMap<Screen, Entry>().apply { put(Screen.Home, stack.first()) }

    val current get() = stack.last()

    /** Whether music plays or waits in pause: the music page then opens on it. */
    var musicOn: () -> Boolean = { false }

    fun push(screen: Screen) {
        current.focus.pending = true
        // Back from the player, the music page shows what plays, not the album chosen before it (2026-12-23).
        if (screen is Screen.MusicPlayer) stack.firstOrNull { it.screen == Screen.Music }?.focus?.key = MUSIC_NOW
        stack.add(Entry(screen))
    }

    /** Swaps the page under the rail. Each tab keeps its own place. */
    fun tab(screen: Screen) {
        if (current.screen == screen) return
        val entry = tabs.getOrPut(screen) { Entry(screen) }
        entry.focus.pending = true
        toMusicPlaying(entry)
        stack.clear()
        stack.add(entry)
    }

    /** The music page, opened from the rail or chosen there again: on what plays, its pause key under the finger. */
    fun toMusicPlaying(entry: Entry = current) {
        if (entry.screen == Screen.Music && musicOn()) entry.focus.key = MUSIC_NOW
    }

    fun back(): Boolean {
        if (stack.size <= 1) return false
        stack.removeAt(stack.lastIndex)
        return true
    }

    fun replace(screen: Screen) {
        stack[stack.lastIndex] = Entry(screen)
    }

    fun reset() {
        tabs.clear()
        val home = Entry(Screen.Home)
        tabs[Screen.Home] = home
        stack.clear()
        stack.add(home)
    }
}

/** The pause key of what plays, at the top of the music page. */
const val MUSIC_NOW = "music:now"

val LocalNav = staticCompositionLocalOf<Nav> { error("no nav") }
val LocalEntry = staticCompositionLocalOf<Entry> { error("no entry") }
val LocalSession = staticCompositionLocalOf<Session> { error("no session") }

/** The rail's current item, for the page that hands focus to it. */
val LocalRailFocus = staticCompositionLocalOf { androidx.compose.ui.focus.FocusRequester() }

/** Whether the rail is open over the page. */
val LocalRailOpen = staticCompositionLocalOf { androidx.compose.runtime.mutableStateOf(false) }

sealed interface Load<out T> {
    data object Loading : Load<Nothing>
    data class Ready<T>(val value: T) : Load<T>
    data class Failed(val error: Throwable) : Load<Nothing>
}

/** Replies seen in this run: what is on screen when coming back is there at once, then refreshed. */
/**
 * A yes or no about the server and this account (has channels, has music, has a private space), kept a few
 * minutes: the rail is drawn again on every page and would otherwise ask each time.
 */
object Presence {
    private val seen = HashMap<String, Pair<Long, Boolean>>()

    suspend fun of(key: String, maxAgeMs: Long = 5 * 60_000L, ask: suspend () -> Boolean): Boolean {
        synchronized(this) { seen[key]?.takeIf { System.currentTimeMillis() - it.first < maxAgeMs }?.let { return it.second } }
        val answer = ask()
        synchronized(this) { seen[key] = System.currentTimeMillis() to answer }
        return answer
    }

    @Synchronized fun clear() = seen.clear()
}

object Replies {
    private val map = object : LinkedHashMap<String, Any?>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Any?>?) = size > 80
    }

    @Synchronized fun get(key: String): Any? = map[key]
    @Synchronized fun put(key: String, value: Any?) { map[key] = value }
    /** Another account, or another server: nothing said about the last one is kept. */
    @Synchronized fun clear() {
        map.clear()
        Presence.clear()
        dev.protoflix.tv.ui.player.MusicPlayback.stop()
        dev.protoflix.tv.data.ServerModules.clear()
        dev.protoflix.tv.data.ModuleSurfaces.clear()
        dev.protoflix.tv.data.YtGets.clear()
    }
}

/** The viewer asked again after a failure: every page that failed loads anew, and what was said of the server is forgotten. */
object Reload {
    var gen by androidx.compose.runtime.mutableIntStateOf(0)
        private set

    fun again() {
        Presence.clear()
        gen++
    }
}

/**
 * Loads once per key. A stale reply shows while the new one comes; an expired session returns to sign-in.
 * With [refreshMs], it also asks again each time the app comes back and every so often while it is in front:
 * a reply that says nothing new changes nothing on screen.
 */
/** How often a page of titles looks for new ones while it is on screen. */
const val TITLES_REFRESH_MS = 120_000L

@Suppress("UNCHECKED_CAST")
@Composable
fun <T> rememberLoad(key: String, refreshMs: Long? = null, fetch: suspend () -> T): State<Load<T>> {
    val session = LocalSession.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val state = remember(key) {
        mutableStateOf<Load<T>>(Replies.get(key)?.let { Load.Ready(it as T) } ?: Load.Loading)
    }
    val again = Reload.gen
    LaunchedEffect(key, again) {
        if (state.value is Load.Failed) state.value = Load.Loading
        suspend fun load() {
            try {
                val value = fetch()
                Replies.put(key, value)
                if ((state.value as? Load.Ready)?.value != value) state.value = Load.Ready(value)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                android.util.Log.w("ProtoFlix", "load failed: $key", e)
                if (e is ApiError && e.status == 401) session.signedOut()
                else if (state.value !is Load.Ready) state.value = Load.Failed(e)
            }
        }
        if (refreshMs == null) {
            load()
        } else {
            lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                while (true) {
                    load()
                    delay(refreshMs)
                }
            }
        }
    }
    return state
}
