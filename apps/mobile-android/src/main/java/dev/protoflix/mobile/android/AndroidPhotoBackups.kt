package dev.protoflix.mobile.android

import android.Manifest
import android.app.Notification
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
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Log
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.Wire
import dev.protoflix.core.backup.BackupLog
import dev.protoflix.core.backup.BackupPlan
import dev.protoflix.core.backup.BackupStatus
import dev.protoflix.core.backup.BackupStop
import dev.protoflix.core.backup.PhotoBackup
import dev.protoflix.mobile.PhotoAccess
import dev.protoflix.mobile.PhotoBackups
import dev.protoflix.mobile.ui.Openings
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.io.File

/**
 * The phone's side of the photo backup: Android's job scheduler wakes it once an hour at best, on the network the
 * person chose, app closed or not, after a restart too; it stops it as soon as that network goes, and the next wake
 * goes on from there. No service that stays, no library for it. The choices, the log and the state are each account's.
 */
class AndroidPhotoBackups(private val app: MobileApp) : PhotoBackups {
    private val source = DevicePhotos(app)
    private val jobs by lazy { app.getSystemService(JobScheduler::class.java) }
    private val networks by lazy { app.getSystemService(ConnectivityManager::class.java) }

    /** One copy at a time, whichever job woke it. */
    private val one = Mutex()

    private val shown = MutableStateFlow(BackupStatus())
    @Volatile private var shownFor: String? = null

    private val account: String? get() = app.platform.settings["account_id"]

    override val status: StateFlow<BackupStatus>
        get() {
            val who = account
            synchronized(this) {
                if (shownFor != who) {
                    shownFor = who
                    shown.value = who?.let(::lastStatus) ?: BackupStatus()
                }
            }
            return shown
        }

    override var plan: BackupPlan
        get() = account?.let(::planOf) ?: BackupPlan()
        set(value) {
            val who = account ?: return
            app.platform.settings["$PLAN@$who"] = Wire.encodeToString(BackupPlan.serializer(), value)
            app.platform.settings[TOLD] = null
            cancelJobs() // what runs was started under the choices of before
            if (value.on) {
                schedule()
                runNow()
            } else {
                show(who, status.value.copy(running = false, stop = null, name = ""))
            }
        }

    private fun planOf(who: String): BackupPlan? =
        app.platform.settings["$PLAN@$who"]?.let { runCatching { Wire.decodeFromString(BackupPlan.serializer(), it) }.getOrNull() }

    /** What was last shown, without the "running" of a process that died. */
    private fun lastStatus(who: String): BackupStatus =
        (app.platform.settings["$STATUS@$who"]?.let { runCatching { Wire.decodeFromString(BackupStatus.serializer(), it) }.getOrNull() } ?: BackupStatus())
            .copy(running = false, name = "")

    private fun show(who: String, s: BackupStatus) {
        synchronized(this) { if (shownFor == null || shownFor == who) { shownFor = who; shown.value = s } }
        if (!s.running) app.platform.settings["$STATUS@$who"] = Wire.encodeToString(BackupStatus.serializer(), s)
    }

    /* Access */

    override fun access(): PhotoAccess = when {
        granted(if (Build.VERSION.SDK_INT >= 33) Manifest.permission.READ_MEDIA_IMAGES else Manifest.permission.READ_EXTERNAL_STORAGE) -> PhotoAccess.ALL
        Build.VERSION.SDK_INT >= 34 && granted(Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED) -> PhotoAccess.SOME
        else -> PhotoAccess.NONE
    }

    private fun granted(permission: String) = app.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    override suspend fun askAccess(): PhotoAccess {
        val ask = buildList {
            add(if (Build.VERSION.SDK_INT >= 33) Manifest.permission.READ_MEDIA_IMAGES else Manifest.permission.READ_EXTERNAL_STORAGE)
            if (Build.VERSION.SDK_INT >= 34) add(Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED)
            if (Build.VERSION.SDK_INT >= 29) add(Manifest.permission.ACCESS_MEDIA_LOCATION)
        }
        (app.activity.get() as? MainActivity)?.askPhotos(ask.toTypedArray())
        return access()
    }

    override fun openSettings() {
        app.startActivity(
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", app.packageName, null)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }

    override suspend fun albums() = source.albums()

    override fun nowSeconds(): Long = System.currentTimeMillis() / 1000

    /* When it runs */

    /** The hourly look, for an account that turned the backup on; nothing for the others. */
    fun schedule() {
        val p = plan
        if (!p.on) return
        val network = if (p.wifiOnly) JobInfo.NETWORK_TYPE_UNMETERED else JobInfo.NETWORK_TYPE_ANY
        if (jobs.getPendingJob(HOURLY)?.extras?.getInt(NETWORK, -1) == network) return
        jobs.schedule(job(HOURLY, network).setPeriodic(PERIOD).build())
    }

    override fun runNow() {
        val p = plan
        if (!p.on) return
        val network = if (p.wifiOnly) JobInfo.NETWORK_TYPE_UNMETERED else JobInfo.NETWORK_TYPE_ANY
        jobs.schedule(job(NOW, network).setBackoffCriteria(RETRY, JobInfo.BACKOFF_POLICY_EXPONENTIAL).build())
    }

    private fun job(id: Int, network: Int) = JobInfo.Builder(id, ComponentName(app, PhotoBackupJob::class.java))
        .setRequiredNetworkType(network)
        .setPersisted(true)
        .setExtras(android.os.PersistableBundle().apply { putInt(NETWORK, network) })

    private fun cancelJobs() {
        jobs.cancel(HOURLY)
        jobs.cancel(NOW)
    }

    /** The person signed out: nothing more leaves. Their choices wait for them to come back. */
    fun stop() = cancelJobs()

    override fun waitsForWifi(): Boolean = plan.wifiOnly && metered()

    private fun metered() = networks.activeNetwork == null || networks.isActiveNetworkMetered

    /* The copy itself */

    /** True when it should be tried again soon. */
    suspend fun work(): Boolean {
        // Behind the one that ends, if any: the choices may have changed since it started.
        one.withLock {
            // One account and one token from start to end: someone else signing in meanwhile never receives these photos.
            val settings = app.platform.settings
            val who = settings["account_id"] ?: return false
            val server = settings["server"] ?: return false
            val token = settings["token"] ?: return false
            val plan = planOf(who)?.takeIf { it.on } ?: return false
            val before = lastStatus(who)
            var last = before
            if (access() == PhotoAccess.NONE) {
                end(who, before.copy(stop = BackupStop.NO_ACCESS))
                return false
            }
            val api = Api(server, { token }, { app.session.deviceSecret(server) }, OkHttpTransport(app.http), "android-mobile")
            val backup = PhotoBackup(
                api, source, FileLog(File(app.filesDir, "photo-backup/${who.filter { it.isLetterOrDigit() || it == '_' }}.log")),
                may = {
                    // Turned off, other choices, signed out: not one more piece, even if Android is slow to stop the job.
                    if (settings["account_id"] != who || planOf(who) != plan) throw CancellationException("the choices changed")
                    if (plan.wifiOnly && metered()) BackupStop.WIFI else null
                },
                now = System::currentTimeMillis,
                show = { last = it; show(who, it) },
            )
            val end = try {
                backup.run(plan, before)
            } catch (e: Throwable) {
                // Stopped by Android or by a change of the choices, or an error of ours: what the screen says is no longer "running".
                show(who, last.copy(running = false, name = ""))
                throw e
            }
            end(who, end)
            return end.stop?.retry == true
        }
    }

    private fun end(who: String, s: BackupStatus) {
        show(who, s)
        val settings = app.platform.settings
        val text = when (s.stop) {
            BackupStop.QUOTA -> R.string.n_photos_quota
            BackupStop.SERVER_FULL -> R.string.n_photos_disk
            BackupStop.NO_SPACE -> R.string.n_photos_no_space
            BackupStop.NO_ACCESS -> R.string.n_photos_no_access
            BackupStop.SIGNED_OUT -> R.string.n_photos_signed_out
            // Passes by itself: the screen says it, no need to disturb.
            BackupStop.NETWORK, BackupStop.SERVER, BackupStop.WIFI -> return
            null -> {
                settings[TOLD] = null
                app.getSystemService(NotificationManager::class.java).cancel(NOTIFICATION)
                return
            }
        }
        // Said once, until it passes: what only the person can mend.
        if (settings[TOLD] == s.stop?.name || NotificationCheck.onScreen() || !NotificationCheck.allowed(app)) return
        settings[TOLD] = s.stop?.name
        tell(app.getString(text))
    }

    private fun tell(text: String) {
        val manager = app.getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(CHANNEL) == null) {
            manager.createNotificationChannel(NotificationChannel(CHANNEL, app.getString(R.string.channel_photos), NotificationManager.IMPORTANCE_DEFAULT))
        }
        val tap = PendingIntent.getActivity(
            app, NOTIFICATION,
            Intent(app, MainActivity::class.java).putExtra(NotificationCheck.EXTRA_OPEN, Openings.PHOTOS).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        manager.notify(
            NOTIFICATION,
            Notification.Builder(app, CHANNEL).setSmallIcon(R.drawable.ic_notification).setContentTitle(app.getString(R.string.n_photos_title))
                .setContentText(text).setStyle(Notification.BigTextStyle().bigText(text)).setContentIntent(tap).setAutoCancel(true).build(),
        )
    }

    private companion object {
        const val PLAN = "photo_backup"
        const val STATUS = "photo_backup_status"
        const val TOLD = "photo_backup_told"
        const val NETWORK = "network"
        const val HOURLY = 1002
        const val NOW = 1003
        const val NOTIFICATION = 7002
        const val CHANNEL = "photos"
        const val PERIOD = 60 * 60 * 1000L
        const val RETRY = 60 * 1000L
    }
}

/** The log in the app's own files, a line at a time, written through before the next photo. */
private class FileLog(private val file: File) : BackupLog {
    // A line cut by a dead battery has no end: it is not read, and the next one starts on its own line.
    override fun read(): List<String> {
        val text = if (file.isFile) file.readText() else return emptyList()
        if (text.isNotEmpty() && !text.endsWith("\n")) file.appendText("\n")
        return text.substringBeforeLast('\n', "").split('\n').filter { it.isNotEmpty() }
    }

    override fun add(line: String) {
        file.parentFile?.mkdirs()
        java.io.FileOutputStream(file, true).use {
            it.write((line + "\n").toByteArray())
            it.fd.sync()
        }
    }
}

/** What Android wakes: runs the copy, and lets go when Android says so (no more Wi-Fi, its time spent). */
class PhotoBackupJob : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    // Android keeps one service for both jobs: each has its own work.
    private val works = mutableMapOf<Int, Job>()

    override fun onStartJob(params: JobParameters): Boolean {
        works[params.jobId] = scope.launch {
            val again = try {
                (applicationContext as MobileApp).photos.work()
            } catch (e: CancellationException) {
                jobFinished(params, false) // unheard when Android itself stopped it
                throw e
            } catch (e: Exception) {
                Log.w("ProtoFlix", "photo backup failed", e)
                false
            }
            jobFinished(params, again)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        works.remove(params.jobId)?.cancel()
        return true
    }
}
