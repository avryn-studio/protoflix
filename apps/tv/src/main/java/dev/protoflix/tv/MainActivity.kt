package dev.protoflix.tv

import android.content.Intent
import android.os.Bundle
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import dev.protoflix.tv.data.screenOfDeepLink
import dev.protoflix.tv.ui.AppRoot
import dev.protoflix.tv.ui.DeepLinks
import dev.protoflix.tv.ui.RootFocus
import dev.protoflix.tv.ui.saver.Saver

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) follow(intent)
        setContent { AppRoot() }
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (Saver.key(event)) return true
        // A key with nothing focused in the app goes nowhere: focus is put back on the page instead.
        if (event.action == KeyEvent.ACTION_DOWN && !RootFocus.has && RootFocus.restore()) return true
        return super.dispatchKeyEvent(event)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        follow(intent)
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
