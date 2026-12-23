package dev.protoflix.mobile.android

import android.Manifest
import android.app.ActivityManager
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.app.Notification as SystemNotification
import dev.protoflix.mobile.ui.Openings
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ClientBuild
import dev.protoflix.core.api.Notification
import dev.protoflix.core.api.notifications
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * The phone asks its server what is new, every quarter of an hour at best, as Android allows (ADR 0034): the way
 * without Google, and the safety net under the push ([Push]), which is instant. What it learns becomes the system's
 * notifications, in the phone's language; touching one opens the page it is about.
 */
class NotificationCheck : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var work: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        work = scope.launch {
            runCatching { check(this@NotificationCheck) }
            jobFinished(params, false)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        work?.cancel()
        return true
    }

    companion object {
        private const val JOB_ID = 1001
        private const val AFTER = "notified_after"
        private const val WHO = "notified_for"
        private const val SHOWN = "notified_ids"
        private const val KEEP_SHOWN = 100
        private const val APP_TOLD = "app_update_told"
        private const val APP_NOTIFICATION = 7001
        const val EXTRA_OPEN = "dev.protoflix.open"

        /**
         * Asks Android to run the check periodically, on any network; kept across restarts. Every quarter of an hour
         * without the push; every 6 hours, when Android likes within the last one, while the push works: the check is
         * then only its safety net, and the phone sleeps (security audit V1, zone 13). Called again when the push
         * starts or stops working, it moves to the other pace.
         */
        fun schedule(context: Context) {
            val jobs = context.getSystemService(JobScheduler::class.java)
            val period = if (Push.active(context)) PUSHED_PERIOD else ALONE_PERIOD
            if (jobs.getPendingJob(JOB_ID)?.intervalMillis == period) return
            val job = JobInfo.Builder(JOB_ID, ComponentName(context, NotificationCheck::class.java))
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setPersisted(true)
            if (period == PUSHED_PERIOD) job.setPeriodic(period, PUSHED_FLEX) else job.setPeriodic(period)
            jobs.schedule(job.build())
        }

        private const val ALONE_PERIOD = 15 * 60 * 1000L
        private const val PUSHED_PERIOD = 6 * 60 * 60 * 1000L
        private const val PUSHED_FLEX = 60 * 60 * 1000L

        fun cancel(context: Context) {
            context.getSystemService(JobScheduler::class.java).cancel(JOB_ID)
            prefs(context).edit().remove(AFTER).apply()
        }

        private fun prefs(context: Context) = context.getSharedPreferences("protoflix", Context.MODE_PRIVATE)

        /** Reads what came after the last one seen, and shows it. */
        suspend fun check(context: Context) {
            val app = context.applicationContext as MobileApp
            val prefs = prefs(context)
            // The secrets are sealed: read through the app's settings, which open them.
            val settings = app.platform.settings
            val server = settings["server"] ?: return
            val token = settings["token"] ?: return
            val api = Api(server, { token }, { app.session.deviceSecret(server) }, dev.protoflix.core.api.OkHttpTransport(app.http), "android-mobile")
            // Apart: a server that cannot say its notifications may still offer a new version, and the reverse.
            runCatching { appUpdate(context, api) }.onFailure { android.util.Log.w("ProtoFlix", "app update check failed", it) }
            // The home screen's « Reprendre » follows what was watched elsewhere (the TV, the web).
            runCatching { ResumeWidget.refresh(context) }
            // Another sign-in (another account, another server) starts again from now.
            val who = (server + token).hashCode().toString()
            if (prefs.getString(WHO, null) != who) prefs.edit().putString(WHO, who).remove(AFTER).apply()
            // The first look only notes where things stand ("" when the server has nothing yet): a phone that just
            // signed in is not told a month of past alerts, and the first real one is not taken for the past.
            val first = !prefs.contains(AFTER)
            val after = prefs.getString(AFTER, null)?.ifEmpty { null }
            val news = api.notifications(after, limit = if (first) 1 else 50)
            prefs.edit().putString(AFTER, news.firstOrNull()?.id ?: after.orEmpty()).apply()
            if (first) return
            // Oldest first, so that the newest ends on top.
            news.reversed().forEach { present(context, it) }
        }

        /**
         * A newer version of this app on its server: said once per version. On screen, the app's own window says it
         * (it asks each time the app comes to the front); elsewhere, a notification, and touching it opens the app,
         * where the window waits. Before, a version published while the app sat in the background went unseen.
         */
        private suspend fun appUpdate(context: Context, api: Api) {
            val build = api.androidMobileBuild()
            if (build.version_code <= BuildConfig.VERSION_CODE) return
            val prefs = prefs(context)
            if (prefs.getLong(APP_TOLD, 0) >= build.version_code) return
            if (!onScreen()) {
                if (!allowed(context)) return // told once notifications are allowed
                showAppUpdate(context, build)
            }
            prefs.edit().putLong(APP_TOLD, build.version_code).apply()
        }

        internal fun onScreen(): Boolean {
            val me = ActivityManager.RunningAppProcessInfo()
            ActivityManager.getMyMemoryState(me)
            return me.importance <= ActivityManager.RunningAppProcessInfo.IMPORTANCE_FOREGROUND
        }

        internal fun allowed(context: Context) = Build.VERSION.SDK_INT < 33 ||
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

        private fun showAppUpdate(context: Context, build: ClientBuild) {
            val manager = context.getSystemService(NotificationManager::class.java)
            if (manager.getNotificationChannel("updates") == null) {
                manager.createNotificationChannel(
                    NotificationChannel("updates", context.getString(R.string.channel_updates), NotificationManager.IMPORTANCE_DEFAULT),
                )
            }
            val tap = PendingIntent.getActivity(
                context, APP_NOTIFICATION,
                Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            val text = context.getString(R.string.n_app_update_text, build.version_name)
            val notification = SystemNotification.Builder(context, "updates")
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(context.getString(R.string.n_app_update))
                .setContentText(text)
                .setStyle(SystemNotification.BigTextStyle().bigText(text))
                .setContentIntent(tap)
                .setAutoCancel(true)
                .build()
            manager.notify(APP_NOTIFICATION, notification)
        }

        /**
         * Shows [n] unless it was shown already: a notification comes by push at once and by the check later, and
         * one the user dismissed must not come back. The last ids shown are kept.
         */
        @Synchronized
        fun present(context: Context, n: Notification) {
            if (Build.VERSION.SDK_INT >= 33 &&
                context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
            ) return
            val prefs = prefs(context)
            val shown = prefs.getString(SHOWN, "").orEmpty().split(' ').filter { it.isNotEmpty() }
            if (n.id in shown) return
            show(context, n)
            prefs.edit().putString(SHOWN, (shown + n.id).takeLast(KEEP_SHOWN).joinToString(" ")).apply()
        }

        private fun show(context: Context, n: Notification) {
            val (title, text, open) = words(context, n) ?: return
            val manager = context.getSystemService(NotificationManager::class.java)
            val channel = when {
                n.kind.startsWith("download.") -> "downloads"
                n.kind.startsWith("wish.") -> "wishes"
                n.kind.startsWith("request.") || n.kind == "title.arrived" -> "requests"
                else -> "server"
            }
            if (manager.getNotificationChannel(channel) == null) {
                manager.createNotificationChannel(
                    NotificationChannel(
                        channel,
                        context.getString(
                            when (channel) {
                                "downloads" -> R.string.channel_downloads
                                "wishes" -> R.string.channel_wishes
                                "requests" -> R.string.channel_requests
                                else -> R.string.channel_server
                            },
                        ),
                        if (channel == "server") NotificationManager.IMPORTANCE_HIGH else NotificationManager.IMPORTANCE_DEFAULT,
                    ),
                )
            }
            val tap = PendingIntent.getActivity(
                context, n.id.hashCode(),
                Intent(context, MainActivity::class.java).putExtra(EXTRA_OPEN, open).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            val notification = SystemNotification.Builder(context, channel)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(title)
                .setContentText(text)
                .setStyle(SystemNotification.BigTextStyle().bigText(text))
                .setContentIntent(tap)
                .setAutoCancel(true)
                .build()
            manager.notify(n.id.hashCode(), notification)
        }

        /** The words of a notification, and the page it opens; null for a kind this version does not know. */
        private fun words(context: Context, n: Notification): Triple<String, String, String>? {
            val p = n.params
            return when (n.kind) {
                "guardian.alert" -> Triple(
                    context.getString(if (p["severity"] == "critical") R.string.n_guardian_critical else R.string.n_guardian_warning),
                    context.getString(guardianKind(p["kind"])), "server",
                )
                "job.failed" -> Triple(context.getString(R.string.n_job_failed), p["label"].orEmpty(), "server")
                "errors.repeated" -> Triple(
                    context.getString(R.string.n_errors_repeated),
                    context.getString(R.string.n_errors_repeated_text, p["message"].orEmpty(), p["count"].orEmpty()), "server",
                )
                "update.available" -> Triple(context.getString(R.string.n_update), context.getString(R.string.n_update_text, p["version"].orEmpty()), "server")
                "download.done" -> Triple(context.getString(R.string.n_download_done), p["name"].orEmpty(), "downloads")
                "wish.arrived" -> Triple(context.getString(R.string.n_wish_arrived), p["name"].orEmpty(), "title/" + p["item"].orEmpty())
                "download.failed" -> Triple(context.getString(R.string.n_download_failed), p["name"].orEmpty(), "downloads")
                // « Demandes » (ADR 0071): a new one opens the administration, an answer the account's own list.
                "request.new" -> Triple(
                    context.getString(R.string.n_request_new),
                    context.getString(R.string.n_request_new_text, asked(context, p), p["from"].orEmpty()), "server",
                )
                "request.accepted" -> Triple(context.getString(R.string.n_request_accepted), asked(context, p), Openings.REQUESTS)
                "request.refused" -> Triple(context.getString(R.string.n_request_refused), asked(context, p), Openings.REQUESTS)
                "title.arrived" -> Triple(
                    context.getString(R.string.n_title_arrived), asked(context, p),
                    p["item"]?.let { Openings.title(it) } ?: Openings.REQUESTS,
                )
                else -> null
            }
        }

        /** « Titre (2024), saison 2 »: what a request is about. */
        private fun asked(context: Context, p: Map<String, String>): String {
            val name = p["title"].orEmpty() + p["year"]?.takeIf { it.isNotBlank() }?.let { " ($it)" }.orEmpty()
            val season = p["season"]?.toIntOrNull() ?: return name
            return if (season == 0) context.getString(R.string.n_request_specials, name) else context.getString(R.string.n_request_season, name, season)
        }

        private fun guardianKind(kind: String?) = when (kind) {
            "corrupted" -> R.string.n_g_corrupted
            "unreadable" -> R.string.n_g_unreadable
            "unstable" -> R.string.n_g_unstable
            "disk_absent" -> R.string.n_g_disk_absent
            "read_only" -> R.string.n_g_read_only
            "low_space" -> R.string.n_g_low_space
            "smart_failing" -> R.string.n_g_smart_failing
            "smart_degrading" -> R.string.n_g_smart_degrading
            else -> R.string.n_g_other
        }
    }
}
