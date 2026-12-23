package dev.protoflix.tv.ui.saver

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.screensaver.Backdrop
import dev.protoflix.core.screensaver.Scene
import dev.protoflix.tv.ui.player.MusicKeys

/** The screen savers one can choose from, on each TV. */
enum class SaverKind {
    Pictures, Fireside, Christmas;

    /** One of the fires: chosen on this TV, needing nothing from the server. */
    val fire get() = this != Pictures
}

/**
 * The screen saver's state for the whole app (ADR 0043): the scene the server gave, when the last key came, and
 * whether it shows. The scene comes from the module `screensaver`; without it, the library's own backdrops make one,
 * for the preview and for the Android screen saver, but the app then never starts it by itself.
 */
object Saver {
    /**
     * Minutes without a key before the app shows it by itself; 0: never. The module decides. Without it, only a
     * fireside starts alone, after five minutes: someone chose it on this TV, and it needs nothing from the server.
     */
    fun idleMinutes(kind: SaverKind, moduleOn: Boolean, scene: Scene?): Int =
        if (moduleOn) scene?.settings?.idle_min ?: 0 else if (kind.fire) 5 else 0

    var showing by mutableStateOf(false)
    var scene by mutableStateOf<Scene?>(null)
        private set
    /** Whether the server has the module: without it the app does not start the screen saver after idle. */
    var moduleOn by mutableStateOf(false)
        private set
    var lastKey by mutableLongStateOf(System.currentTimeMillis())
        private set
    private var loadedAt = 0L

    fun touched() {
        lastKey = System.currentTimeMillis()
    }

    private var swallowUp = false

    /**
     * Every key of the remote, seen by the activity before Compose: the key that wakes the screen saver does nothing
     * else, nor does its release. Taken there, not in Compose, which only hands a key to the focused element: with
     * nothing focused under the screen saver (a page that changed while it showed), no key reached it and it stayed
     * until the app was forced to stop (2026-11-23). Volume keys still go to the set.
     */
    fun key(event: android.view.KeyEvent): Boolean {
        touched()
        when (event.keyCode) {
            android.view.KeyEvent.KEYCODE_VOLUME_UP, android.view.KeyEvent.KEYCODE_VOLUME_DOWN, android.view.KeyEvent.KEYCODE_VOLUME_MUTE -> return false
        }
        // The music goes on behind: its keys drive it, and the screen saver stays.
        if (showing && MusicKeys.overSaver(event)) return true
        if (showing) {
            if (event.action == android.view.KeyEvent.ACTION_DOWN) {
                showing = false
                swallowUp = true
            }
            return true
        }
        if (swallowUp && event.action == android.view.KeyEvent.ACTION_UP) {
            swallowUp = false
            return true
        }
        return false
    }

    /** The scene, asked again once its refresh_s has passed; the library's backdrops when the module is off. */
    suspend fun load(api: Api, force: Boolean = false): Scene? {
        val s = scene
        if (!force && s != null && System.currentTimeMillis() - loadedAt < s.refresh_s * 1000L) return s
        val fresh = try {
            api.screensaverScene().also { moduleOn = true }
        } catch (e: ApiError) {
            if (e.status == 404) moduleOn = false
            if (e.status == 404) fallback(api) else s ?: fallback(api)
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Exception) {
            s ?: fallback(api)
        }
        if (fresh != null) {
            val withImages = if (fresh.backdrops.isEmpty()) fresh.copy(backdrops = fallback(api)?.backdrops.orEmpty()) else fresh
            scene = withImages
            loadedAt = System.currentTimeMillis()
        }
        return scene
    }

    /** Films and series of the library, by their backdrops: a scene without the module. */
    private suspend fun fallback(api: Api): Scene? = runCatching {
        val items = api.items(kind = "movie", limit = 40).items + api.items(kind = "series", limit = 20).items
        Scene(backdrops = items.mapNotNull { i -> i.art("backdrop")?.url?.let { Backdrop(it, "library", i.title, i.id) } }.shuffled())
    }.getOrNull()
}
