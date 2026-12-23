package dev.protoflix.mobile.android

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.sendRemote
import dev.protoflix.mobile.remote.CastNotice
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * What the phone drives on a TV, in the notifications (ADR 0044): pause, play, stop, and the remote at a touch. The
 * phone listens to the TV only while the app is in front: outside it, the notification shows what it knew last, and
 * goes by itself once the title must be over.
 */
internal object CastNotification {
    private const val CHANNEL = "cast"
    private const val ID = 4400
    private const val PAUSED_MS = 4 * 60 * 60_000L
    private const val MARGIN_MS = 10 * 60_000L

    fun show(context: Context, n: CastNotice?) {
        val manager = context.getSystemService(NotificationManager::class.java)
        if (n == null) return manager.cancel(ID)
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        if (manager.getNotificationChannel(CHANNEL) == null) {
            // Silent: it accompanies a film, it announces nothing.
            manager.createNotificationChannel(NotificationChannel(CHANNEL, context.getString(R.string.channel_cast), NotificationManager.IMPORTANCE_LOW))
        }
        val open = PendingIntent.getActivity(
            context, ID,
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP).putExtra(NotificationCheck.EXTRA_OPEN, "tv/" + n.deviceId),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val turn = if (n.playing) action(context, n, "pause", R.drawable.ic_widget_pause, R.string.n_cast_pause)
        else action(context, n, "resume", R.drawable.ic_widget_play, R.string.n_cast_play)
        manager.notify(ID, Notification.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(n.title.ifBlank { context.getString(R.string.n_cast_remote) })
            .setContentText(context.getString(R.string.n_cast_on, n.tv))
            .setContentIntent(open)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setTimeoutAfter(if (n.playing && n.leftMs > 0) n.leftMs + MARGIN_MS else PAUSED_MS)
            .addAction(turn)
            .addAction(action(context, n, "stop", R.drawable.ic_notification, R.string.n_cast_stop))
            .build())
    }

    private fun action(context: Context, n: CastNotice, command: String, icon: Int, label: Int): Notification.Action {
        val intent = Intent(context, CastButtons::class.java).setAction(command)
            .putExtra("device", n.deviceId).putExtra("tv", n.tv).putExtra("title", n.title).putExtra("left", n.leftMs)
        val press = PendingIntent.getBroadcast(context, command.hashCode(), intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        return Notification.Action.Builder(Icon.createWithResource(context, icon), context.getString(label), press).build()
    }
}

/** The notification's buttons. */
class CastButtons : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val device = intent.getStringExtra("device") ?: return
        val command = when (intent.action) {
            "pause" -> RemoteCommand.pause
            "resume" -> RemoteCommand.resume
            "stop" -> RemoteCommand.stop
            else -> return
        }
        val app = context.applicationContext as MobileApp
        val done = goAsync()
        scope.launch {
            try {
                // Not sent: the TV is off, or this phone away from the server. Nothing is left to drive from here.
                val sent = withTimeoutOrNull(8_000) { runCatching { app.session.api!!.sendRemote(device, command) }.isSuccess } == true
                CastNotification.show(app, if (!sent || command.type == "stop") null else CastNotice(
                    device, intent.getStringExtra("tv").orEmpty(), intent.getStringExtra("title").orEmpty(), command.type == "resume", intent.getLongExtra("left", 0)))
            } finally {
                done.finish()
            }
        }
    }

    private companion object {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    }
}
