package dev.protoflix.mobile.ui

import android.app.Activity
import android.app.PictureInPictureParams
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.os.Build
import android.util.Rational
import android.view.SurfaceView
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.app.PictureInPictureModeChangedInfo
import androidx.core.util.Consumer
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.core.playback.Media3Player

@Composable
actual fun VideoSurface(player: MediaPlayer, modifier: Modifier) {
    val exo = (player as Media3Player).exo
    AndroidView(
        factory = { SurfaceView(it).also(exo::setVideoSurfaceView) },
        modifier = modifier,
        onRelease = { exo.clearVideoSurfaceView(it) },
    )
}

/**
 * What the activity reads when the person leaves it: before Android 12, picture in picture is entered by hand in
 * onUserLeaveHint; from 12, the parameters set here enter it by themselves.
 */
object PictureInPicture {
    @Volatile
    var wanted: Boolean = false

    @Volatile
    var aspect: Rational? = null

    fun params(): PictureInPictureParams = PictureInPictureParams.Builder().apply {
        aspect?.let(::setAspectRatio)
        if (Build.VERSION.SDK_INT >= 31) setAutoEnterEnabled(wanted).setSeamlessResizeEnabled(true)
    }.build()

    /** From the activity's onUserLeaveHint. */
    fun enterIfWanted(activity: Activity) {
        if (wanted && Build.VERSION.SDK_INT < 31) runCatching { activity.enterPictureInPictureMode(params()) }
    }
}

private fun Context.activity(): ComponentActivity? = when (this) {
    is ComponentActivity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}

@Composable
actual fun PlayerWindow(playing: Boolean, aspect: Float?, onPip: (Boolean) -> Unit, onBackground: () -> Unit, onForeground: () -> Unit, landscape: Boolean) {
    val activity = LocalContext.current.activity() ?: return
    val pip = rememberUpdatedState(onPip)
    val background = rememberUpdatedState(onBackground)
    val foreground = rememberUpdatedState(onForeground)

    DisposableEffect(activity) {
        val window = activity.window
        // A player that closes gives the page back its window a moment later: the next one (the next episode) takes
        // it over as it is, landscape, without a turn to portrait and back between the two.
        val pending = Handover.restore
        if (pending != null) {
            window.decorView.removeCallbacks(pending)
            Handover.restore = null
        }
        val (orientation, rotation) = Handover.page.takeIf { pending != null }
            ?: (activity.requestedOrientation to window.attributes.rotationAnimation)
        Handover.page = orientation to rotation
        // The screen turns with a dissolve while the player is up (and on the way back): not the jump of the usual turn.
        window.attributes = window.attributes.apply { rotationAnimation = WindowManager.LayoutParams.ROTATION_ANIMATION_CROSSFADE }
        val bars = WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        bars.hide(WindowInsetsCompat.Type.systemBars())
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        val pipListener = Consumer<PictureInPictureModeChangedInfo> { pip.value(it.isInPictureInPictureMode) }
        activity.addOnPictureInPictureModeChangedListener(pipListener)
        var away = false
        val power = activity.getSystemService(android.os.PowerManager::class.java)
        val lifecycle = LifecycleEventObserver { _, event ->
            when (event) {
                // A picture in picture stays on screen: only a real departure frees the session, or the screen turned off.
                Lifecycle.Event.ON_STOP -> if (!activity.isInPictureInPictureMode || !power.isInteractive) { away = true; background.value() }
                Lifecycle.Event.ON_START -> if (away) { away = false; foreground.value() }
                else -> Unit
            }
        }
        activity.lifecycle.addObserver(lifecycle)
        // Put up with the app already away, it never hears ON_STOP: the next episode would play behind the home screen.
        if (!activity.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
            away = true
            background.value()
        }

        onDispose {
            activity.lifecycle.removeObserver(lifecycle)
            activity.removeOnPictureInPictureModeChangedListener(pipListener)
            PictureInPicture.wanted = false
            if (Build.VERSION.SDK_INT >= 26) runCatching { activity.setPictureInPictureParams(PictureInPicture.params()) }
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            val back = Runnable {
                Handover.restore = null
                bars.show(WindowInsetsCompat.Type.systemBars())
                activity.requestedOrientation = orientation
                // The turn back is still a dissolve; the usual turn comes back once it is over.
                window.decorView.postDelayed({ window.attributes = window.attributes.apply { rotationAnimation = rotation } }, 1500)
            }
            Handover.restore = back
            window.decorView.postDelayed(back, HANDOVER_MS)
        }
    }

    // Landscape once the curtain covers the page: the turn happens on black.
    LaunchedEffect(landscape) {
        if (landscape) activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    }

    LaunchedEffect(playing, aspect) {
        PictureInPicture.wanted = playing
        // Android refuses ratios beyond 2.39:1 either way.
        PictureInPicture.aspect = aspect?.coerceIn(1 / 2.39f, 2.39f)?.let { Rational((it * 1000).toInt(), 1000) }
        runCatching { activity.setPictureInPictureParams(PictureInPicture.params()) }
    }
}

/** How long a closed player waits before giving the page its window back: a next player opening meanwhile keeps it. */
private const val HANDOVER_MS = 300L

/** The page's window as it was before the first player (orientation, rotation animation), and its pending return. */
private object Handover {
    var restore: Runnable? = null
    var page: Pair<Int, Int>? = null
}
