package dev.protoflix.tv.data

import android.content.Context
import androidx.compose.runtime.mutableStateMapOf
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.YtGet
import dev.protoflix.core.api.ytGet
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.launch

/**
 * The songs of YouTube Music being brought into the library (ADR 0051), as the web keeps them (web/src/lib/ytmusic.ts):
 * where each link stands, and, across runs, the album each link became, so getting it again plays it at once. The
 * work belongs to the app, not to a page: leaving the page lets the download go on.
 */
object YtGets {
    val states = mutableStateMapOf<String, YtGet>()
    private val running = HashMap<String, Deferred<Album>>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private fun prefs(context: Context) = context.getSharedPreferences("ytmusic", Context.MODE_PRIVATE)

    /** The album a link became, for this account: another account's library may not hold it. */
    private fun keyOf(account: String?, link: String) = "${account.orEmpty()}|$link"

    fun known(context: Context, account: String?, link: String): String? =
        (states[link] as? YtGet.Ready)?.albumId ?: prefs(context).getString(keyOf(account, link), null)

    /** Where [link] stands: a get under way or done this run, else Ready if an earlier run brought it in. */
    fun state(context: Context, account: String?, link: String?): YtGet? {
        if (link == null) return null
        return states[link] ?: prefs(context).getString(keyOf(account, link), null)?.let { YtGet.Ready(it) }
    }

    /**
     * Brings [link] in; [then] gets the album once it is in the library, [failed] is told if it cannot be. A link
     * already coming is not asked twice: the second caller waits for the same download.
     */
    fun get(context: Context, api: Api, account: String?, link: String, failed: () -> Unit = {}, then: (Album) -> Unit = {}) {
        val app = context.applicationContext
        val coming = running[link]?.takeIf { it.isActive } ?: scope.async {
            api.ytGet(link, known(app, account, link)) { states[link] = it }.also { album ->
                prefs(app).edit().putString(keyOf(account, link), album.id).apply()
            }
        }.also { d ->
            running[link] = d
            d.invokeOnCompletion { if (running[link] === d) running.remove(link) }
        }
        scope.launch {
            runCatching { coming.await() }.onSuccess(then).onFailure { failed() }
        }
    }

    /** Another account or server: nothing under way is shown for it. */
    fun clear() {
        states.clear()
    }
}
