package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.runtime.staticCompositionLocalOf

/** The tabs of the bar at the bottom, as on the web's phone layout, and the pages modules add there (ADR 0030). */
sealed interface Tab {
    data object Home : Tab
    data object Movies : Tab
    data object Series : Tab
    data object Search : Tab
    data object Music : Tab
    /** The books, where the server has some for this account. */
    data object Books : Tab
    /** Live TV, where the server has channels. */
    data object Live : Tab
    data object Admin : Tab

    /** A module's page, a surface of placement nav. */
    data class Module(val module: String, val name: String, val label: String, val icon: String?) : Tab
}

sealed interface Route {
    /** The tab's own page. */
    data object Root : Route
    data class Title(val id: String) : Route

    /** The server's download queue; [prefill] is a link or a magnet shared to the app. */
    data class Downloads(val prefill: String?) : Route

    /** A page of a module, opened by another of its pages or a title's button; [itemId] is the title it is about. */
    data class Surface(val module: String, val name: String, val label: String, val params: Map<String, String>, val itemId: String?) : Route

    /**
     * Full screen, over the tab bar. [parentId] is an episode's series. [cast]: played on that Cast receiver, the phone
     * its remote; [atMs]: from there (a switch between the phone and the TV keeps the place).
     */
    data class Player(
        val id: String,
        val parentId: String?,
        val fromStart: Boolean,
        val cast: dev.protoflix.mobile.cast.CastDevice? = null,
        val atMs: Long? = null,
    ) : Route

    /** A TV driven from the phone (ADR 0044); without one, the TV driven last, or what to do when there is none. */
    data class Remote(val deviceId: String = "") : Route

    /** What the app carries from others, and under which licences. */
    data object Licenses : Route

    /** An album, or one of the account's playlists shown as one. */
    data class Album(val id: String, val playlist: Boolean) : Route

    data class Artist(val id: String) : Route

    /** The account itself: name and colour, a TV to sign in, password, devices. */
    data object Account : Route

    /** The admin's queue of titles matched below the confidence threshold. */
    data object Identify : Route

    /** The account's list: films and series kept to watch. */
    data object MyList : Route

    /** Asking for a title the server does not have, and what became of each (ADR 0071); [query] fills its search. */
    data class Requests(val query: String = "") : Route

    /** What the account watched to the end, by day. */
    data object History : Route

    /** Someone credited on titles, and what they are credited on here. */
    data class Person(val id: String, val name: String) : Route

    /** The films, or the series, of one genre: opened from the search. */
    data class Genre(val kind: String, val name: String) : Route

    /** A saga and its titles. */
    data class Saga(val id: String, val name: String) : Route

    /** An album (MPREb_…), an artist (UC…) or a playlist (VL…) of YouTube Music (ADR 0051). */
    data class YouTube(val id: String) : Route

    data class Book(val id: String) : Route

    /** A book open, full screen. [fileId]: another of its files than the one being read; [fresh]: from the beginning. */
    data class BookReader(val id: String, val fileId: String? = null, val fresh: Boolean = false) : Route

    /** A channel, full screen, from its live edge. */
    data class Channel(val channelId: String, val name: String) : Route

    /** A file played as it is, full screen: a recording of the box ([growing] while it is still being made). */
    data class Clip(val url: String, val title: String, val growing: Boolean) : Route

    /** The account's own space: its videos and photos, seen by it alone. */
    data object MyLibrary : Route

    /** The phone's photos copied to the account's own space: turned on, its albums, where it stands. */
    data object PhotoBackup : Route

    /** One photo of the account's album, full screen; a swipe walks the album. */
    data class Photo(val index: Int) : Route

    /** A title kept on the device, played from its file, network or not. */
    data class Kept(val copyId: String) : Route
}

/**
 * One stack of pages per tab, like the system apps: a tab keeps where it was while another is used, and touching
 * the current tab again goes back to its top. No navigation library: this is all of it.
 */
class Nav {
    var tab by mutableStateOf<Tab>(Tab.Home)
        private set
    private val stacks = mutableMapOf<Tab, SnapshotStateList<Route>>()

    private fun stackOf(t: Tab): SnapshotStateList<Route> = stacks.getOrPut(t) { mutableStateListOf(Route.Root) }

    /** A page left for good: its kept state (scroll, fields) can go. Set by the app's page holder. */
    var forget: (String) -> Unit = {}

    private fun key(t: Tab, s: List<Route>, depth: Int) = "$t/$depth/${s[depth - 1]}"

    /** Takes the top page of [t]'s stack off, and forgets its state. */
    private fun pop(t: Tab, s: SnapshotStateList<Route>) {
        forget(key(t, s, s.size))
        s.removeAt(s.lastIndex)
    }

    val stack: List<Route> get() = stackOf(tab)
    val top: Route get() = stack.last()
    val canGoBack: Boolean get() = stack.size > 1 || tab != Tab.Home

    fun open(route: Route) {
        stackOf(tab).add(route)
    }

    /** In place of the page at the top: the next episode replaces the one that ended. */
    fun replace(route: Route) {
        val s = stackOf(tab)
        forget(key(tab, s, s.size))
        s[s.lastIndex] = route
    }

    fun select(t: Tab) {
        if (t == tab) {
            val s = stackOf(t)
            while (s.size > 1) pop(t, s)
        } else {
            tab = t
        }
    }

    /** False when there is nowhere to go back to: the system then leaves the app. */
    fun back(): Boolean {
        val s = stackOf(tab)
        return when {
            s.size > 1 -> { pop(tab, s); true }
            tab != Tab.Home -> { tab = Tab.Home; true }
            else -> false
        }
    }

    /** A key for the state of the page at the top, so that each one keeps its scroll while covered. */
    val topKey: String get() = key(tab, stack, stack.size)
}

val LocalNav = staticCompositionLocalOf<Nav> { error("no nav") }

/** The system's back gesture or button, where the platform has one. */
@Composable
expect fun SystemBack(enabled: Boolean, onBack: () -> Unit)

/**
 * What a page outside the app asks to open (a notification, a home-screen widget), as [dev.protoflix.mobile.Session.opening]
 * carries it: a word ("downloads", "server", "music") or a title to play where it was left.
 */
object Openings {
    const val MUSIC = "music"
    const val PHOTOS = "photos"
    const val REQUESTS = "requests"
    private const val TITLE = "title/"
    private const val PLAY = "play/"

    /** Plays [id] (an episode: [parentId] is its series) from where it was left. */
    fun play(id: String, parentId: String?): String? {
        if (!plain(id) || (parentId != null && !plain(parentId))) return null
        return PLAY + id + (parentId?.let { "/$it" } ?: "")
    }

    /** The page of [id]: a title that arrived. */
    fun title(id: String): String? = if (plain(id)) TITLE + id else null

    /** The title [title] asked for; null for any other opening, or one that is not well-formed. */
    fun titleOf(opening: String): Route.Title? =
        opening.takeIf { it.startsWith(TITLE) }?.removePrefix(TITLE)?.takeIf { plain(it) }?.let { Route.Title(it) }

    /** The player [play] asked for; null for any other opening, or one made by hand that is not well-formed. */
    fun player(opening: String): Route.Player? {
        if (!opening.startsWith(PLAY)) return null
        val parts = opening.removePrefix(PLAY).split('/')
        if (parts.size !in 1..2 || parts.any { !plain(it) }) return null
        return Route.Player(parts[0], parts.getOrNull(1), fromStart = false)
    }

    private fun plain(id: String) = id.isNotEmpty() && id.length <= 128 && id.all { it.isLetterOrDigit() || it == '-' || it == '_' }
}
