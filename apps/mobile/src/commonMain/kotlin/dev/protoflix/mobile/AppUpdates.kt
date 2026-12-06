package dev.protoflix.mobile

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ClientBuild
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * What only the platform can do to update the app (ADR 0033, step 9): Android hands the file to its installer, which
 * asks for a confirmation and refuses a file not signed like the installed app. iOS updates through its store: none.
 */
interface AppInstaller {
    /** The installed version, compared to the server's. */
    val versionCode: Long

    /**
     * Fetches [build] from [api], checks its fingerprint, and hands it to the system, which asks the person; null when
     * handed over, else why not.
     */
    suspend fun install(api: Api, build: ClientBuild, progress: (Float) -> Unit): String?
}

/**
 * The app updates itself from its own server, as the TV does: never from elsewhere, so it never falls out of step
 * with the API it talks to. One touch in the account panel; Android then asks to confirm.
 */
class AppUpdates(private val installer: AppInstaller?) {
    /** Outlives the account panel: closing it does not stop a download under way. */
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    sealed interface Step {
        data object Idle : Step
        data class Downloading(val fraction: Float) : Step
        /** Handed to the system, which shows its own confirmation. */
        data object Confirming : Step
        data class Failed(val reason: String?) : Step
    }

    /** A newer version waiting on the server, or null. */
    var available by mutableStateOf<ClientBuild?>(null)
        private set
    var step by mutableStateOf<Step>(Step.Idle)
        private set

    suspend fun check(api: Api) {
        val mine = installer?.versionCode ?: return
        val build = runCatching { api.androidMobileBuild() }.getOrNull() ?: return
        available = build.takeIf { it.version_code > mine }
    }

    /**
     * What Android answered once the file was handed over: [reason] null when the person declined (the offer comes
     * back as it was), else the install failed, and the panel says so rather than waiting on a window that never came.
     */
    fun answered(reason: String?) {
        step = if (reason == null) Step.Idle else Step.Failed(reason)
    }

    /** Starts the download and the install, in a scope of its own. */
    fun install(api: Api) {
        val build = available ?: return
        val i = installer ?: return
        if (step is Step.Downloading) return
        step = Step.Downloading(0f)
        scope.launch {
            val failure = try {
                i.install(api, build) { step = Step.Downloading(it) }
            } catch (e: CancellationException) {
                step = Step.Idle
                throw e
            } catch (e: Exception) {
                e.message ?: "failed"
            }
            step = if (failure == null) Step.Confirming else Step.Failed(failure)
        }
    }
}
