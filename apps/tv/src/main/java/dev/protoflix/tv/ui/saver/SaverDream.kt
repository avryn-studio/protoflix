package dev.protoflix.tv.ui.saver

import android.content.Context
import android.os.PowerManager
import android.service.dreams.DreamService
import android.view.KeyEvent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ComposeView
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.foundation.layout.fillMaxSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.setViewTreeLifecycleOwner
import androidx.lifecycle.setViewTreeViewModelStoreOwner
import androidx.savedstate.SavedStateRegistry
import androidx.savedstate.SavedStateRegistryController
import androidx.savedstate.SavedStateRegistryOwner
import androidx.savedstate.setViewTreeSavedStateRegistryOwner
import dev.protoflix.tv.app
import dev.protoflix.tv.ui.Look
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.player.MusicKeys
import kotlinx.coroutines.delay

/**
 * ProtoFlix as Android's own screen saver (ADR 0043): chosen in the TV's settings, it shows the same scene as the app,
 * day and night, outside the app too. A key wakes the TV as with any screen saver. Signed out, or the server away, it
 * still shows the clock on black.
 */
class SaverDream : DreamService(), LifecycleOwner, SavedStateRegistryOwner, ViewModelStoreOwner {
    private val registry = LifecycleRegistry(this)
    private val saved = SavedStateRegistryController.create(this)
    private val store = ViewModelStore()

    override val lifecycle: Lifecycle get() = registry
    override val savedStateRegistry: SavedStateRegistry get() = saved.savedStateRegistry
    override val viewModelStore: ViewModelStore get() = store

    override fun onCreate() {
        super.onCreate()
        saved.performRestore(null)
        registry.currentState = Lifecycle.State.CREATED
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        isInteractive = false
        isFullscreen = true
        isScreenBright = true
        val session = app.session
        val view = ComposeView(this).apply {
            setViewTreeLifecycleOwner(this@SaverDream)
            setViewTreeSavedStateRegistryOwner(this@SaverDream)
            setViewTreeViewModelStoreOwner(this@SaverDream)
            setContent {
                // Drawn in 1920×1080 units, as the app is.
                val density = Density(resources.displayMetrics.widthPixels / 1920f, 1f)
                val look = remember { Look(this@SaverDream) }
                LaunchedEffect(Unit) {
                    while (true) {
                        session.api?.let { Saver.load(it) }
                        delay((Saver.scene?.refresh_s ?: 60).coerceIn(30, 300) * 1000L)
                    }
                }
                CompositionLocalProvider(
                    LocalDensity provides density,
                    LocalEffects provides look.effects,
                    LocalServerBase provides (session.server ?: ""),
                ) {
                    SaverScreen(Saver.scene, Modifier.fillMaxSize())
                }
            }
        }
        setContentView(view)
    }

    /** The music's keys drive it, as over the app's own screen saver; any other wakes the TV. */
    override fun dispatchKeyEvent(event: KeyEvent): Boolean = MusicKeys.overSaver(event) || super.dispatchKeyEvent(event)

    override fun onDreamingStarted() {
        super.onDreamingStarted()
        registry.currentState = Lifecycle.State.RESUMED
        showing = this
    }

    override fun onDreamingStopped() {
        if (showing === this) showing = null
        registry.currentState = Lifecycle.State.CREATED
        super.onDreamingStopped()
    }

    override fun onDetachedFromWindow() {
        registry.currentState = Lifecycle.State.DESTROYED
        store.clear()
        if (showing === this) showing = null
        super.onDetachedFromWindow()
    }

    companion object {
        @Volatile private var showing: SaverDream? = null

        /**
         * Ends Android's screen saver as a key would, waking the TV (ADR 0044: a film sent from the phone). Android
         * does not end it for an activity opened behind it: the film would play under the screen saver.
         *
         * The screen is woken by a wake lock that wakes it (Android 14 honours that only with TURN_SCREEN_ON): that
         * ends the screen saver as a key does. The dream is never ended by the app itself: past the TV's sleep delay,
         * Android puts a TV to sleep when its dream ends without a wake. On the reference TV, DreamService.wakeUp and
         * finish both turned the TV off (2026-11-10). The lock lasts a few seconds; the player then keeps the screen on.
         */
        /** Android's screen saver shows, ProtoFlix's own. */
        val dreaming: Boolean get() = showing != null

        /**
         * Whether this app may wake the screen. Android 14 gives that as a special access, refused by default on the
         * reference TV: without it the TV cannot be woken out of its screen saver by the app.
         */
        fun canWake(context: Context): Boolean {
            if (android.os.Build.VERSION.SDK_INT < android.os.Build.VERSION_CODES.UPSIDE_DOWN_CAKE) return true
            val ops = context.getSystemService(android.app.AppOpsManager::class.java)
            val mode = ops.unsafeCheckOpNoThrow("android:turn_screen_on", android.os.Process.myUid(), context.packageName)
            return mode == android.app.AppOpsManager.MODE_ALLOWED ||
                (mode == android.app.AppOpsManager.MODE_DEFAULT &&
                    context.checkSelfPermission(android.Manifest.permission.TURN_SCREEN_ON) == android.content.pm.PackageManager.PERMISSION_GRANTED)
        }

        fun wake(context: Context) {
            if (showing == null) return
            val power = context.getSystemService(PowerManager::class.java)
            @Suppress("DEPRECATION") // the only wake lock an app may use to wake the screen
            val lock = power.newWakeLock(
                PowerManager.SCREEN_BRIGHT_WAKE_LOCK or PowerManager.ACQUIRE_CAUSES_WAKEUP or PowerManager.ON_AFTER_RELEASE,
                "protoflix:remote-wake",
            )
            lock.acquire(WAKE_HOLD_MS)
        }

        private const val WAKE_HOLD_MS = 10_000L
    }
}
