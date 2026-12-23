package dev.protoflix.tv

import android.annotation.SuppressLint
import android.content.Intent
import android.os.Bundle
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import dev.protoflix.tv.data.screenOfDeepLink
import dev.protoflix.tv.ui.AppRoot
import dev.protoflix.tv.ui.DeepLinks
import dev.protoflix.tv.ui.RootFocus
import dev.protoflix.tv.ui.player.MusicKeys
import dev.protoflix.tv.ui.saver.Saver

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) follow(intent)
        setContent { AppRoot() }
    }

    // Android's own Activity.dispatchKeyEvent, public; lint sees androidx.core's restricted copy (RestrictedApi).
    @SuppressLint("RestrictedApi")
    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (Saver.key(event)) return true
        if (MusicKeys.pauses(event)) return true
        // A key with nothing focused in the app goes nowhere: focus is put back on the page instead.
        if (event.action == KeyEvent.ACTION_DOWN && !RootFocus.has && RootFocus.restore()) return true
        return super.dispatchKeyEvent(event)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        follow(intent)
    }

    /**
     * The server proves its key again at each return to the front (audit V1, 6.6). Before super.onStart(): the screens
     * hear of the start after it, and their first request must already wait for the proof (seen on the TV: the home
     * row asked with the token 2 s before the check, 2026-12-01).
     */
    override fun onStart() {
        app.guard.recheck()
        super.onStart()
    }

    /**
     * Coming back to the app is someone at the remote: the key that ended Android's screen saver, or opened the app,
     * never reached it, and the idle count would show the app's own screen saver again within seconds (2026-11-27).
     */
    override fun onResume() {
        super.onResume()
        Saver.touched()
        Saver.showing = false
    }

    override fun onStop() {
        super.onStop()
        // A film just left has moved on: the row on the home screen says so.
        app.syncWatchNext(delayMs = 1500)
    }

    private fun follow(intent: Intent?) {
        screenOfDeepLink(intent?.dataString)?.let { DeepLinks.pending = it }
    }
}
