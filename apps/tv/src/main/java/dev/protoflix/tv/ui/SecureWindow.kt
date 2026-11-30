package dev.protoflix.tv.ui

import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect

/** Screens asking for it at the moment: two may overlap while one leaves and the next comes. */
private var secured = 0

/**
 * While it is composed, the window is kept out of the recent apps' thumbnails and of other apps' screen captures:
 * the private space, its photos, signing in and its codes (audit V1, zone 7).
 */
@Composable
fun SecureWindow() {
    val window = LocalActivity.current?.window ?: return
    DisposableEffect(window) {
        if (secured++ == 0) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        onDispose {
            if (--secured == 0) window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
        }
    }
}
