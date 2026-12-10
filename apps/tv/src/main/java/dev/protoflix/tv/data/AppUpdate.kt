package dev.protoflix.tv.data

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.os.Build
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ClientBuild
import dev.protoflix.core.update.InstallSource
import dev.protoflix.tv.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.security.MessageDigest

/**
 * The app updates itself from its own server, never from elsewhere, so it never falls out of step with the API it
 * talks to. Android asks for a confirmation on screen: one press, never a silent change. The file must match the
 * fingerprint the server gave, and Android refuses it anyway unless it is signed like the app already installed.
 */
object AppUpdate {
    sealed interface Step {
        data object Idle : Step
        data class Downloading(val fraction: Float) : Step
        /** Handed to Android, which shows its own confirmation. */
        data object Confirming : Step
        data class Failed(val reason: String?) : Step
    }

    /** A newer version waiting on the server, or null. */
    var available by mutableStateOf<ClientBuild?>(null)
        private set
    var step by mutableStateOf<Step>(Step.Idle)
        internal set

    suspend fun check(api: Api, context: Context) {
        // Installed by the Play Store, the app is the store's to update (ADR 0063).
        if (InstallSource.byStore(context)) return
        val build = runCatching { api.androidTvBuild() }.getOrNull() ?: return
        available = build.takeIf { it.version_code > BuildConfig.VERSION_CODE }
    }

    suspend fun install(context: Context, api: Api) {
        val build = available ?: return
        step = Step.Downloading(0f)
        try {
            val file = File(context.cacheDir, "update.apk")
            withContext(Dispatchers.IO) {
                file.outputStream().use { out ->
                    api.download(build.url, { bytes, n -> out.write(bytes, 0, n) }) { done ->
                        step = Step.Downloading(if (build.size_bytes > 0) done.toFloat() / build.size_bytes else 0f)
                    }
                }
            }
            withContext(Dispatchers.IO) {
                check(sha256(file) == build.sha256.lowercase()) { "fingerprint" }
                // Android would refuse another signer too, but without a word: said here, before it is asked.
                check(sameSigner(context, file)) { SIGNER }
                commit(context, file)
            }
            step = Step.Confirming
        } catch (e: Exception) {
            step = Step.Failed(e.message)
        }
    }

    /** Why an update was refused: not signed like the app installed. */
    const val SIGNER = "signer"

    /**
     * Whether the file is signed like the app installed, or by a key that took over from it (v3 rotation). What
     * cannot be read is left to Android, which checks it anyway.
     */
    private fun sameSigner(context: Context, file: File): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) return true
        val pm = context.packageManager
        @Suppress("DEPRECATION")
        val mine = runCatching { pm.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES) }.getOrNull()?.signingInfo ?: return true
        @Suppress("DEPRECATION")
        val theirs = pm.getPackageArchiveInfo(file.path, PackageManager.GET_SIGNING_CERTIFICATES)?.signingInfo ?: return true
        val current = mine.apkContentsSigners.map { it.toCharsString() }.toSet()
        val known = (if (theirs.hasMultipleSigners()) theirs.apkContentsSigners else theirs.signingCertificateHistory).map { it.toCharsString() }.toSet()
        return if (theirs.hasMultipleSigners()) known == current else current.all { it in known }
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

    private fun commit(context: Context, file: File) {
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

/** What Android says of the install: the confirmation to show, or why it did not happen. */
class InstallResult : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_INTENT)
                }
                confirm?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)?.let { runCatching { context.startActivity(it) } }
            }
            PackageInstaller.STATUS_SUCCESS -> AppUpdate.step = AppUpdate.Step.Idle
            else -> AppUpdate.step = AppUpdate.Step.Failed(intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE))
        }
    }
}
