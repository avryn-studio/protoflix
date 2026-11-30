package dev.protoflix.tv.ui.surfaces

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Version
import dev.protoflix.core.surfaces.ActionResult
import dev.protoflix.core.surfaces.Block
import dev.protoflix.core.surfaces.LivePatch
import dev.protoflix.core.surfaces.RowAction
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceDoc
import dev.protoflix.core.surfaces.paramText
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.screens.RemoteKeyboard
import dev.protoflix.tv.ui.screens.SidePanel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** Where a surface shows, as the server is told: a title, a moment in it. */
data class SurfaceContext(val itemId: String? = null, val positionMs: Long? = null) {
    fun query(): Map<String, String> = buildMap {
        itemId?.let { put("item_id", it) }
        positionMs?.let { put("position_ms", it.toString()) }
    }

    fun json(): JsonObject = JsonObject(buildMap {
        itemId?.let { put("item_id", JsonPrimitive(it)) }
        positionMs?.let { put("position_ms", JsonPrimitive(it)) }
    })
}

sealed interface SurfaceState {
    data object Loading : SurfaceState
    data class Ready(val doc: SurfaceDoc) : SurfaceState
    data class Failed(val error: Throwable) : SurfaceState
}

/**
 * A surface read and kept fresh as its module asks (refresh_s), only while it is on screen and the app in front,
 * with the last ETag: an unchanged surface costs a 304. [reload] reads it again at once, after an action.
 */
class SurfaceHandle {
    var state by mutableStateOf<SurfaceState>(SurfaceState.Loading)
        internal set
    /** Version 2: what the live route changed since the page was read, by id. */
    val patches = mutableStateMapOf<String, LivePatch>()
    internal var reloads by mutableIntStateOf(0)
    fun reload() { reloads++ }
}

@Composable
fun rememberSurface(module: String, name: String, params: Map<String, String>, context: SurfaceContext): SurfaceHandle {
    val api = LocalSession.current.api!!
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // One handle per surface and place: a tab or a query changes the parameters, and the page shown stays until the new one comes.
    val handle = remember(module, name, context) { SurfaceHandle() }
    LaunchedEffect(handle, handle.reloads, params) {
        val query = context.query() + params.mapKeys { "p.${it.key}" }
        var etag: String? = null
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                var every = 0
                try {
                    val got = api.surface(module, name, query, etag)
                    if (got != null) {
                        etag = got.second
                        handle.patches.clear()
                        handle.state = SurfaceState.Ready(got.first)
                    }
                    every = (handle.state as? SurfaceState.Ready)?.doc?.refreshS ?: 0
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (handle.state !is SurfaceState.Ready) handle.state = SurfaceState.Failed(e)
                    every = 30
                }
                if (every <= 0) break
                delay(every.coerceAtLeast(5) * 1000L)
            }
        }
    }
    // Version 2: the moving parts, read from the live route as often as the page asks, only on screen and in front.
    val liveS = (handle.state as? SurfaceState.Ready)?.doc?.liveS ?: 0
    LaunchedEffect(handle, liveS, params) {
        if (liveS <= 0) return@LaunchedEffect
        val query = context.query() + params.mapKeys { "p.${it.key}" }
        var etag: String? = null
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                delay(liveS.coerceAtLeast(2) * 1000L)
                try {
                    val got = api.surfaceLive(module, name, query, etag) ?: continue
                    etag = got.second
                    if (got.first.reload) handle.reload() else got.first.patches.forEach { handle.patches[it.id] = it }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                }
            }
        }
    }
    return handle
}

/** What the blocks of one surface share, for the composition under it. */
@Composable
fun rememberSurfaceScope(handle: SurfaceHandle, actions: SurfaceActions, params: Map<String, String>, setParam: (String, String) -> Unit): SurfaceScope =
    remember(handle, actions, params) { SurfaceScope(handle.patches, params, setParam) { t, a, p -> actions.menu = Triple(t, a, p) } }

/**
 * What a surface's actions do on the TV. Moving through the catalogue and between pages is the app's own; an action of
 * the module goes through the server, after a confirmation when the module asks for one, and its answer is shown.
 */
class SurfaceActions(
    val module: String,
    private val name: String,
    private val context: SurfaceContext,
    private val handle: SurfaceHandle,
    private val run: (suspend () -> Unit) -> Unit,
    private val open: (Screen) -> Unit,
    private val callServer: suspend (String, JsonObject) -> ActionResult?,
) {
    var confirming by mutableStateOf<Pair<SurfaceAction, Map<String, JsonElement>>?>(null)
    var message by mutableStateOf<Pair<String, String>?>(null)
    var form by mutableStateOf<Block.Form?>(null)
    /** Version 2: a row's actions, in their panel. */
    var menu by mutableStateOf<Triple<String, List<RowAction>, SurfaceAction?>?>(null)
    /** A panel is over the page: when it goes, the focus goes back where it was. */
    val overlayOpen get() = confirming != null || menu != null || form != null

    fun handle(a: SurfaceAction, values: Map<String, JsonElement>) {
        when (a.type) {
            "open_item" -> a.item_id?.let { open(Screen.Title(it)) }
            "play" -> a.item_id?.let { open(Screen.Player(it)) }
            "open_surface" -> a.surface?.let { s -> open(Screen.Surface(module, s, "", a.params.mapValues { it.value.paramText() }, context.itemId)) }
            "invoke" -> if (a.confirm != null && confirming == null) confirming = a to values else invoke(a, values)
        }
    }

    fun confirmed() {
        val (a, v) = confirming ?: return
        confirming = null
        invoke(a, v)
    }

    private fun invoke(a: SurfaceAction, values: Map<String, JsonElement>) {
        val action = a.action ?: return
        val body = JsonObject(mapOf("params" to JsonObject(a.params), "values" to JsonObject(values), "context" to context.json()))
        run {
            val result = try {
                callServer(action, body)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                message = (if ((e as? ApiError)?.status == 429) "too_many" else "failed") to "error"
                return@run
            }
            form = null
            when (result) {
                // An action said in a message has most often changed the page too: it is read again (304 if not).
                is ActionResult.Toast -> { message = result.text to result.tone; handle.reload() }
                ActionResult.Refresh, null -> handle.reload()
                is ActionResult.OpenSurface -> open(Screen.Surface(module, result.surface, "", result.params.mapValues { it.value.paramText() }, context.itemId))
                is ActionResult.OpenItem -> open(Screen.Title(result.itemId))
                is ActionResult.ShowForm -> form = result.form
            }
        }
    }
}

@Composable
fun rememberSurfaceActions(module: String, name: String, context: SurfaceContext, handle: SurfaceHandle): SurfaceActions {
    val api = LocalSession.current.api!!
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    return remember(module, name, context, handle) {
        SurfaceActions(module, name, context, handle, run = { block -> scope.launch { block() } }, open = { nav.push(it) }) { action, body ->
            api.surfaceAction(module, name, action, body)
        }
    }
}

/**
 * Says that what is shown comes from a module, by its name, and from where when not the official repository: a
 * module's page, form or question looks like the app's own, and must not pass for it (audit V1, zone 5).
 */
@Composable
fun ModuleOrigin(module: String, modifier: Modifier = Modifier) {
    val (name, source) = ModuleSurfaces.origin(module)
    val text = if (source == null) stringResource(R.string.surface_from_module, name) else stringResource(R.string.surface_from_module_source, name, source)
    T(text, Type.Small, Tok.TextMuted, modifier, maxLines = 1)
}

/** A confirmation, a message, a form: drawn over the surface, the first two leave by themselves or by Back. */
@Composable
fun SurfaceOverlays(actions: SurfaceActions) {
    actions.message?.let { (text, tone) ->
        LaunchedEffect(text) { delay(4000); actions.message = null }
        val shown = when (text) {
            "too_many" -> stringResource(R.string.surface_too_many)
            "failed" -> stringResource(R.string.surface_failed)
            else -> text
        }
        Box(Modifier.fillMaxSize().padding(bottom = 64.dp), contentAlignment = Alignment.BottomCenter) {
            Row(
                Modifier.clip(Tok.RPill).background(Tok.FloatBg).padding(horizontal = 28.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Box(Modifier.padding(top = 2.dp).clip(Tok.RPill).background(toneColor(tone)).padding(5.dp))
                T(shown, Type.Label, maxLines = 2)
            }
        }
    }
    actions.confirming?.let { (a, _) ->
        SidePanel {
            val focus = remember { FocusRequester() }
            LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
            Column(verticalArrangement = Arrangement.spacedBy(20.dp)) {
                ModuleOrigin(actions.module)
                T(a.confirm.orEmpty(), Type.H2, maxLines = 4)
                // What cannot be undone starts on Cancel: an OK pressed twice does no harm.
                Button(stringResource(R.string.surface_confirm), if (a.destructive) Modifier else Modifier.focusRequester(focus), kind = if (a.destructive) ButtonKind.Primary else ButtonKind.Contrast) { actions.confirmed() }
                Button(stringResource(R.string.surface_keep), if (a.destructive) Modifier.focusRequester(focus) else Modifier) { actions.confirming = null }
            }
        }
    }
    actions.menu?.let { (title, list, primary) ->
        SidePanel {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                ModuleOrigin(actions.module)
                RowActionsPanel(title, list, primary) { a ->
                    actions.menu = null
                    actions.handle(a, emptyMap())
                }
            }
        }
    }
    actions.form?.let { f ->
        SidePanel {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                // A module's form, never the app's own: what is typed here goes to the module.
                item(key = "origin") { ModuleOrigin(actions.module) }
                surfaceItems(listOf(f), actions::handle, "form")
                item { Button(stringResource(R.string.surface_cancel), Modifier.padding(top = 8.dp)) { actions.form = null } }
            }
        }
    }
}

/**
 * A module's page: from the rail, or opened by another page of the same module. Its title is the module's, or the
 * rail's label until the first answer.
 */
@Composable
fun SurfacePageScreen(args: Screen.Surface) {
    val context = remember(args.itemId) { SurfaceContext(itemId = args.itemId) }
    var params by remember(args) { mutableStateOf(args.params) }
    val handle = rememberSurface(args.module, args.name, params, context)
    val actions = rememberSurfaceActions(args.module, args.name, context, handle)
    val scope = rememberSurfaceScope(handle, actions, params) { k, v -> params = params + (k to v) }
    val focus = remember { FocusRequester() }
    CompositionLocalProvider(LocalSurface provides scope) {
    Box(Modifier.fillMaxSize().background(Tok.Bg)) {
        when (val s = handle.state) {
            SurfaceState.Loading -> Unit
            is SurfaceState.Failed -> EmptyState(Icons.WifiOff, stringResource(R.string.surface_unavailable), null, Modifier.padding(start = Tok.PageStart))
            is SurfaceState.Ready -> if (s.doc.blocks.any { it is Block.Search }) {
                SearchPage(s.doc, args.label, actions)
            } else {
                val covered = actions.overlayOpen
                LaunchedEffect(covered) { if (!covered) runCatching { focus.requestFocus() } }
                // A new page that took away the focused line leaves the focus nowhere, and the rail would take it:
                // it stays on the page. The loss happens as the new page is laid out, just before this runs.
                val lostAt = remember { longArrayOf(0L) }
                LaunchedEffect(s.doc) {
                    if (SystemClock.uptimeMillis() - lostAt[0] < 150 && !actions.overlayOpen) runCatching { focus.requestFocus() }
                }
                val list = androidx.compose.foundation.lazy.rememberLazyListState()
                LazyColumn(
                    Modifier.fillMaxSize().fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }).focusRequester(focus).focusRestorer()
                        .onFocusChanged { if (!it.hasFocus) lostAt[0] = SystemClock.uptimeMillis() },
                    state = list,
                    verticalArrangement = Arrangement.spacedBy(18.dp),
                    contentPadding = PaddingValues(start = Tok.PageStart, end = 96.dp, top = 56.dp, bottom = 64.dp),
                ) {
                    item(key = "title") {
                        Column(Modifier.padding(bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            // A page that opens on its own header needs no title above it; whose it is shows always.
                            if (s.doc.blocks.firstOrNull() !is Block.Header) T(s.doc.title ?: args.label, Type.H1, maxLines = 1)
                            ModuleOrigin(args.module)
                            if (s.doc.stale) T(stringResource(R.string.surface_stale), Type.Small, Tok.TextMuted, maxLines = 1)
                        }
                    }
                    if (s.doc.blocks.isEmpty()) item(key = "empty") { T(stringResource(R.string.surface_nothing), Type.Body, Tok.TextMuted) }
                    surfaceItems(s.doc.blocks, actions::handle)
                }
            }
        }
        SurfaceOverlays(actions)
    }
    }
}

/**
 * A page with a search: what comes before it on top, then the app's keyboard on the left and the results on the
 * right, as in the app's own search. The query is sent when the fingers rest.
 */
@Composable
private fun SearchPage(doc: SurfaceDoc, label: String, actions: SurfaceActions) {
    val i = doc.blocks.indexOfFirst { it is Block.Search }
    val search = doc.blocks[i] as Block.Search
    val scope = LocalSurface.current
    var query by remember(search.param) { mutableStateOf(scope?.params?.get(search.param) ?: search.value) }
    LaunchedEffect(query) {
        delay(search.debounceMs.coerceAtLeast(200).toLong())
        if (query.isEmpty() || query.length >= search.minLength) scope?.setParam(search.param, query)
    }
    Column(Modifier.fillMaxSize().padding(start = Tok.PageStart, end = 64.dp, top = 40.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        val before = doc.blocks.take(i)
        if (before.isEmpty()) T(doc.title ?: label, Type.H1, maxLines = 1)
        ModuleOrigin(actions.module)
        before.forEach { SurfaceBlock(it, actions::handle) }
        Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(40.dp)) {
            Column(Modifier.width(500.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
                Box(Modifier.fillMaxWidth().clip(Tok.RMd).background(Tok.Surface2).padding(horizontal = 22.dp, vertical = 18.dp)) {
                    if (query.isEmpty()) T(search.placeholder.orEmpty(), Type.Title, Tok.TextDim, maxLines = 1) else T(query, Type.Title, maxLines = 1)
                }
                RemoteKeyboard(query) { query = it.take(200) }
            }
            LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(bottom = 64.dp)) {
                surfaceItems(doc.blocks.drop(i + 1), actions::handle, "results")
            }
        }
    }
}

/** A surface in a panel from the right edge: a title page's button, a line of the player. */
@Composable
fun SurfacePanelContent(module: String, name: String, label: String, context: SurfaceContext) {
    var params by remember { mutableStateOf(emptyMap<String, String>()) }
    val handle = rememberSurface(module, name, params, context)
    val actions = rememberSurfaceActions(module, name, context, handle)
    val scope = rememberSurfaceScope(handle, actions, params) { k, v -> params = params + (k to v) }
    val focus = remember { FocusRequester() }
    val covered = actions.overlayOpen
    LaunchedEffect(handle.state is SurfaceState.Ready, covered) { if (!covered) runCatching { focus.requestFocus() } }
    CompositionLocalProvider(LocalSurface provides scope) {
    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.focusRequester(focus).focusRestorer(),verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item(key = "title") { T((handle.state as? SurfaceState.Ready)?.doc?.title ?: label, Type.H2, maxLines = 2) }
            item(key = "origin") { ModuleOrigin(module, Modifier.padding(bottom = 8.dp)) }
            when (val s = handle.state) {
                SurfaceState.Loading -> item { T(stringResource(R.string.player_loading), Type.Small, Tok.TextMuted) }
                is SurfaceState.Failed -> item { T(stringResource(R.string.surface_unavailable), Type.Body, Tok.TextMuted) }
                is SurfaceState.Ready -> surfaceItems(s.doc.blocks, actions::handle)
            }
        }
        SurfaceOverlays(actions)
    }
    }
}
