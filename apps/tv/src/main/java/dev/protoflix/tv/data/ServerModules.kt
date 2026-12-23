package dev.protoflix.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api

/**
 * The server's active modules (ADR 0022), as it announces them to every client: the app shows what they make
 * possible and nothing else. A module sends no code to a client (ADR 0024): what it adds reaches the TV through the
 * contract, so a module this app does not know is simply not shown. An older server that does not announce its
 * modules leaves [active] null, and each page then asks the route it needs, as before.
 */
object ServerModules {
    var active by mutableStateOf<Set<String>?>(null)
        private set

    /** Read again; true when the set changed, so what was said about the server must be asked again. */
    suspend fun refresh(api: Api): Boolean {
        val now = runCatching { api.modules().toSet() }.getOrNull() ?: return false
        if (now == active) return false
        active = now
        return true
    }

    fun clear() {
        active = null
    }

    /** null: the server does not say, ask the route itself. */
    fun has(id: String): Boolean? = active?.contains(id)

    /** Live TV runs from at least one source. */
    val liveTv: Boolean? get() = active?.let { set -> set.any { it.startsWith("livetv.") } }

    /** The box's recordings exist only with the Freebox source. */
    val recordings: Boolean? get() = has(FREEBOX)

    /** Subtitles found online, by their module. */
    val subtitlesOnline: Boolean? get() = has(OPENSUBTITLES)

    /** Asking the administrator for a title (ADR 0071). */
    val requests: Boolean get() = has(dev.protoflix.core.api.REQUESTS_MODULE) == true

    const val FREEBOX = "livetv.freebox"
    const val OPENSUBTITLES = "subtitles.opensubtitles"
}
