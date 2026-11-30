package dev.protoflix.mobile.ui

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalContext

/** FLAG_SECURE on the activity's window for as long as one secure screen at least is shown. */
@Composable
actual fun SecureScreen() {
    val activity = LocalContext.current.activity() ?: return
    DisposableEffect(activity) {
        SecureWindows.take(activity)
        onDispose { SecureWindows.release(activity) }
    }
}

private object SecureWindows {
    private val held = HashMap<Activity, Int>()

    fun take(a: Activity) {
        val n = (held[a] ?: 0) + 1
        held[a] = n
        if (n == 1) a.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }

    fun release(a: Activity) {
        val n = (held[a] ?: 1) - 1
        if (n > 0) {
            held[a] = n
            return
        }
        held.remove(a)
        a.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }
}

private tailrec fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}
