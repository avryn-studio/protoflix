package dev.protoflix.tv.remote

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import dev.protoflix.tv.R
import dev.protoflix.tv.app

/**
 * Keeps the TV reachable from the phone while it is on (ADR 0044): listening to the server and announcing the TV,
 * even with ProtoFlix closed. Started with the TV and with the app; off from the settings.
 */
class RemoteService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        val n = notification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        else startForeground(ID, n)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // Each start (the app opened, a sign-in) listens again with the session of the moment.
        if (app.session.token != null) RemoteHub.start(this) else RemoteHub.stop(this)
        return START_STICKY
    }

    override fun onDestroy() {
        RemoteHub.stop(this)
        super.onDestroy()
    }

    private fun notification(): Notification {
        val manager = getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(CHANNEL) == null) {
            manager.createNotificationChannel(NotificationChannel(CHANNEL, getString(R.string.remote_channel), NotificationManager.IMPORTANCE_MIN))
        }
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(getString(R.string.remote_channel))
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val ID = 44
        private const val CHANNEL = "remote"

        fun start(context: Context) {
            if (!RemoteHub.enabled(context)) return
            runCatching { context.startForegroundService(Intent(context, RemoteService::class.java)) }
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, RemoteService::class.java))
        }
    }
}

/** The TV turned on, or the app was updated (which stops its service): reachable again without opening ProtoFlix. */
class RemoteBoot : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
            if (context.app.session.token != null) RemoteService.start(context)
        }
    }
}
