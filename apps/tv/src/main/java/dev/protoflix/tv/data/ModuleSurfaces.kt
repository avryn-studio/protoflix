package dev.protoflix.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceRef

/**
 * The surfaces this account may see on the TV, read with the modules (ADR 0030). An older server without them leaves
 * [all] empty: the app is then exactly what it was.
 */
object ModuleSurfaces {
    var all by mutableStateOf<List<SurfaceRef>>(emptyList())
        private set
    private var asked = false

    /** Asked once at least before a page that needs them is built: the home's first floors already have them. */
    suspend fun ensure(api: Api) {
        if (!asked) refresh(api)
    }

    suspend fun refresh(api: Api) {
        asked = true
        val now = runCatching { api.surfaces().surfaces }.getOrNull() ?: return
        val shown = now.filter { it.placement in Placement.known }
        if (shown != all) all = shown
    }

    fun clear() {
        all = emptyList()
        asked = false
    }

    fun at(placement: String): List<SurfaceRef> = all.filter { it.placement == placement }

    /**
     * Whose a surface is, as the viewer reads it: the module's name (its id while the server does not give it), and
     * the source it came from when that is not the official repository.
     */
    fun origin(module: String): Pair<String, String?> {
        val ref = all.firstOrNull { it.module == module }
        val name = ref?.module_name?.takeIf { it.isNotBlank() } ?: module
        return name to ref?.module_source?.takeIf { it.isNotBlank() && it != "official" }
    }
}
