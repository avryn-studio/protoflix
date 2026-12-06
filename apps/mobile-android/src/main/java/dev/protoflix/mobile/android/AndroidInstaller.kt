package dev.protoflix.mobile.android

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.os.Build
import android.util.Log
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ClientBuild
import dev.protoflix.mobile.AppInstaller
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.security.MessageDigest

/**
 * The phone app's update, as the TV's (apps/tv AppUpdate): the file from its own server, its fingerprint checked,
 * then its signer (the installed app's), then Android's installer, which asks the person. Android would refuse another
 * signer anyway, but without a word: checked here first, it is said (audit V1, zone 8). The fingerprint comes from
 * the server itself, and proves the file whole, not where it comes from; the signer does.
 */
class AndroidInstaller(private val context: Context) : AppInstaller {
    override val versionCode: Long = BuildConfig.VERSION_CODE.toLong()

    override suspend fun install(api: Api, build: ClientBuild, progress: (Float) -> Unit): String? {
        val file = File(context.cacheDir, "update.apk")
        withContext(Dispatchers.IO) {
            file.outputStream().use { out ->
                api.download(build.url, { bytes, n -> out.write(bytes, 0, n) }) { done ->
                    progress(if (build.size_bytes > 0) done.toFloat() / build.size_bytes else 0f)
                }
            }
        }
        return withContext(Dispatchers.IO) {
            if (sha256(file) != build.sha256.lowercase()) {
                file.delete()
                return@withContext "fingerprint"
            }
            if (!signedLikeThisApp(file)) {
                file.delete()
                return@withContext "signer"
            }
            commit(file)
            null
        }
    }

    private fun sha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(1 shl 16)
            while (true) {
                val n = input.read(buffer)
                if (n < 0) break
                digest.update(buffer, 0, n)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    /** The file is this app (same package) and one of its signers is the installed app's current one. */
    @Suppress("DEPRECATION")
    private fun signedLikeThisApp(file: File): Boolean = runCatching {
        val pm = context.packageManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            val archive = pm.getPackageArchiveInfo(file.path, PackageManager.GET_SIGNING_CERTIFICATES) ?: return false
            if (archive.packageName != context.packageName) return false
            val info = archive.signingInfo ?: return false
            val theirs = (if (info.hasMultipleSigners()) info.apkContentsSigners else info.signingCertificateHistory).orEmpty().map { it.toByteArray().toList() }.toSet()
            val mine = pm.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES).signingInfo
            val current = (if (mine?.hasMultipleSigners() == true) mine.apkContentsSigners else mine?.signingCertificateHistory?.takeLast(1)?.toTypedArray()).orEmpty()
            current.isNotEmpty() && current.all { it.toByteArray().toList() in theirs }
        } else {
            val archive = pm.getPackageArchiveInfo(file.path, PackageManager.GET_SIGNATURES) ?: return false
            if (archive.packageName != context.packageName) return false
            val theirs = archive.signatures.orEmpty().map { it.toByteArray().toList() }.toSet()
            val mine = pm.getPackageInfo(context.packageName, PackageManager.GET_SIGNATURES).signatures.orEmpty()
            mine.isNotEmpty() && mine.all { it.toByteArray().toList() in theirs }
        }
    }.getOrDefault(false)

    private fun commit(file: File) {
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
            setSize(file.length())
        }
        val id = installer.createSession(params)
        installer.openSession(id).use { session ->
            session.openWrite("protoflix", 0, file.length()).use { out ->
                file.inputStream().use { it.copyTo(out) }
                session.fsync(out)
            }
            val result = Intent(context, InstallResult::class.java).setPackage(context.packageName)
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0)
            session.commit(PendingIntent.getBroadcast(context, id, result, flags).intentSender)
        }
        file.delete()
    }
}

/**
 * What Android says of the install. The confirmation is opened from the app's own screen: started from this receiver
 * it counts as a start from the background, which some phones (Xiaomi's, 2026-12-01: « Mettre à jour » showed « Confirmez
 * l'installation » and no window ever came) refuse without a word. A refusal or a failure is said in the panel.
 */
class InstallResult : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val app = context.applicationContext as MobileApp
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_INTENT)
                } ?: return app.session.updates.answered("confirm")
                waiting = confirm
                // On screen, opened now; else when the app comes back (MainActivity.onResume).
                if (app.session.foreground) app.activity.get()?.let { showWaiting(it) }
            }
            PackageInstaller.STATUS_SUCCESS -> Unit // the app restarts as the new version
            PackageInstaller.STATUS_FAILURE_ABORTED -> app.session.updates.answered(null)
            else -> {
                Log.w("ProtoFlix", "update refused ($status): " + intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE))
                app.session.updates.answered("status_$status")
            }
        }
    }

    companion object {
        /** Android's confirmation, until the app's screen opens it. */
        @Volatile private var waiting: Intent? = null

        /** Opens the confirmation from [activity], on screen: now, or when the app comes back to the front. */
        fun showWaiting(activity: android.app.Activity) {
            val confirm = waiting ?: return
            if (activity.isFinishing || activity.isDestroyed) return
            waiting = null
            runCatching { activity.startActivity(confirm) }.onFailure {
                Log.w("ProtoFlix", "update confirmation not shown", it)
                (activity.application as MobileApp).session.updates.answered("confirm")
            }
        }
    }
}
