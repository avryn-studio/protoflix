package dev.protoflix.mobile.android

import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.result.contract.ActivityResultContracts
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import dev.protoflix.mobile.App
import dev.protoflix.mobile.ui.PictureInPicture

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        // A dark room in every system theme: light icons on the bars, which the pages draw under.
        enableEdgeToEdge(SystemBarStyle.dark(android.graphics.Color.TRANSPARENT), SystemBarStyle.dark(android.graphics.Color.TRANSPARENT))
        super.onCreate(savedInstanceState)
        val app = application as MobileApp
        app.activity = java.lang.ref.WeakReference(this)
        receive(intent)
        setContent { App(app.platform, app.session) }
    }

    private var photosAnswer: CompletableDeferred<Unit>? = null
    private val askPhotos = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        photosAnswer?.complete(Unit)
        photosAnswer = null
    }

    /** Opens the system's question about the photos, and returns once it is answered. */
    suspend fun askPhotos(permissions: Array<String>) {
        val answer = photosAnswer ?: CompletableDeferred<Unit>().also {
            photosAnswer = it
            askPhotos.launch(permissions)
        }
        answer.await()
    }

    private val askNotifications = registerForActivityResult(ActivityResultContracts.RequestPermission()) {}

    override fun onStart() {
        super.onStart()
        (application as MobileApp).session.foreground = true
    }

    override fun onStop() {
        super.onStop()
        (application as MobileApp).session.foreground = false
        // The home screen's « Reprendre » shows where the film was left, once the player told the server.
        ResumeWidget.update(this, after = 3_000)
    }

    override fun onResume() {
        super.onResume()
        val app = application as MobileApp
        // An update handed to Android while the app was not in front: its confirmation opens now.
        InstallResult.showWaiting(this)
        if (app.session.token == null) return
        // After the first picture and off the main thread (security audit V1, zone 13): the crash the last run left,
        // if any, for the admin (ADR 0053); the periodic check; the push's registration (Firebase starts there).
        val api = app.session.api
        window.decorView.post {
            lifecycleScope.launch(Dispatchers.Default) {
                runCatching { NotificationCheck.schedule(app) }
                runCatching { app.photos.schedule() }
                runCatching { Push.ensure(app) }
                api?.let { dev.protoflix.core.api.CrashNote.sendPending(app, it) }
            }
        }
        // Asked once, after signing in: the server has things to say only to someone signed in.
        val prefs = getSharedPreferences("protoflix", MODE_PRIVATE)
        if (Build.VERSION.SDK_INT >= 33 && !prefs.getBoolean("notifications_asked", false) &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            prefs.edit().putBoolean("notifications_asked", true).apply()
            askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        receive(intent)
    }

    /** A link or a magnet shared from another app (a browser, a messenger): the downloads page takes it. */
    private fun receive(intent: Intent?) {
        // A notification touched: the page it is about.
        intent?.getStringExtra(NotificationCheck.EXTRA_OPEN)?.let { (application as MobileApp).session.opening = it }
        if (intent?.action != Intent.ACTION_SEND) return
        val text = intent.getStringExtra(Intent.EXTRA_TEXT) ?: return
        val link = LINK.find(text)?.value ?: return
        (application as MobileApp).session.incoming = link
    }

    private companion object {
        val LINK = Regex("""(magnet:\?\S+|https?://\S+)""", RegexOption.IGNORE_CASE)
    }

    // Before Android 12, a film that plays shrinks to a picture in picture by hand when the person leaves.
    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        PictureInPicture.enterIfWanted(this)
    }
}
