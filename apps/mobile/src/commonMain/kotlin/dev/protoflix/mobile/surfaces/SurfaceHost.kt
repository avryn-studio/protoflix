package dev.protoflix.mobile.surfaces

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.ui.draw.clip
import dev.protoflix.core.surfaces.homeOffers
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.artUrl
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.surfaces.ActionResult
import dev.protoflix.core.surfaces.Block
import dev.protoflix.core.surfaces.LivePatch
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.RowAction
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceDoc
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.core.surfaces.paramText
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.surface_confirm
import dev.protoflix.mobile.res.surface_confirm_destructive
import dev.protoflix.mobile.res.surface_from_module
import dev.protoflix.mobile.res.surface_from_module_source
import dev.protoflix.mobile.res.surface_failed
import dev.protoflix.mobile.res.surface_nothing
import dev.protoflix.mobile.res.surface_stale
import dev.protoflix.mobile.res.surface_too_many
import dev.protoflix.mobile.res.surface_unavailable
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/*
 * The screens of the server's modules on the phone (ADR 0030, client "mobile"): what a module declares in blocks,
 * drawn in this app's own way. A module that says nothing of phones shows here as it does on the web. Placements:
 * a tab of the bar (nav), a row of the home page (home), a section and a button of a title's page (title,
 * title.action). The player's panel (player) waits for its place in the phone's player.
 */

/** The surfaces this account sees on the phone; an older server without them leaves [all] empty. */
class ModuleScreens {
    var all by mutableStateOf<List<SurfaceRef>>(emptyList())
        private set

    /** Every surface the server listed, placements this app does not show included: whose a module is comes from there. */
    private var listed by mutableStateOf<List<SurfaceRef>>(emptyList())

    suspend fun refresh(api: Api) {
        val now = runCatching { api.surfaces().surfaces }.getOrNull() ?: return
        if (now != listed) listed = now
        val shown = now.filter { it.placement in Placement.known }
        if (shown != all) all = shown
    }

    fun clear() {
        all = emptyList()
        listed = emptyList()
    }

    fun at(placement: String): List<SurfaceRef> = all.filter { it.placement == placement }

    /**
     * Whose a surface is, as the viewer reads it: the module's name (its id while the server does not give it), and
     * the source it came from when that is not the official repository.
     */
    fun origin(module: String): Pair<String, String?> {
        val ref = listed.firstOrNull { it.module == module }
        val name = ref?.module_name?.takeIf { it.isNotBlank() } ?: module
        return name to ref?.module_source?.takeIf { it.isNotBlank() && it != "official" }
    }
}

/** "Module “name”", with " · from source" for a module that does not come from the official repository. */
@Composable
internal fun fromModule(module: String): String {
    val (name, source) = LocalSession.current.screens.origin(module)
    return if (source == null) stringResource(Res.string.surface_from_module, name)
    else stringResource(Res.string.surface_from_module_source, name, source)
}

/**
 * Where a surface shows, as the server is told: the title on screen and, in the player, the moment played (the
 * server rounds it to 10 s).
 */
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

/** A surface read and kept fresh as its module asks, with its last ETag; [reload] reads it again at once. */
class SurfaceHandle {
    var state by mutableStateOf<SurfaceState>(SurfaceState.Loading)
        internal set
    /** What the live route changed since the page was read, by id. */
    val patches = mutableStateMapOf<String, LivePatch>()
    internal var reloads by mutableIntStateOf(0)
    fun reload() {
        reloads++
    }
}

@Composable
fun rememberSurface(module: String, name: String, params: Map<String, String>, context: SurfaceContext): SurfaceHandle {
    val api = LocalSession.current.api
    val handle = remember(module, name, context) { SurfaceHandle() }
    LaunchedEffect(handle, handle.reloads, params) {
        if (api == null) return@LaunchedEffect
        val query = context.query() + params.mapKeys { "p.${it.key}" }
        var etag: String? = null
        while (true) {
            var every: Int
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
    // The moving parts, read from the live route as often as the page asks.
    val liveS = (handle.state as? SurfaceState.Ready)?.doc?.liveS ?: 0
    LaunchedEffect(handle, liveS, params) {
        if (liveS <= 0 || api == null) return@LaunchedEffect
        val query = context.query() + params.mapKeys { "p.${it.key}" }
        var etag: String? = null
        while (true) {
            delay(liveS.coerceAtLeast(2) * 1000L)
            try {
                val got = api.surfaceLive(module, name, query, etag) ?: continue
                etag = got.second
                if (got.first.reload) handle.reload() else got.first.patches.forEach { handle.patches[it.id] = it }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiError) {
                // Told to slow down: the server's own delay, at least half a minute.
                if (e.status == 429) delay(maxOf(e.retryAfter, 30) * 1000L)
            } catch (_: Exception) {
            }
        }
    }
    return handle
}

/** What the blocks of one surface share: its live patches, its parameters, its actions sheet. */
class SurfaceScope(
    val patches: SnapshotStateMap<String, LivePatch>,
    val params: Map<String, String>,
    val setParam: (String, String) -> Unit,
    val openMenu: (String, List<RowAction>, SurfaceAction?) -> Unit,
)

val LocalSurface = staticCompositionLocalOf<SurfaceScope?> { null }

typealias OnSurfaceAction = (SurfaceAction, Map<String, JsonElement>) -> Unit

/**
 * What a surface's actions do on the phone. Moving through the catalogue and between pages is the app's own; an
 * action of the module goes through the server, after a confirmation when the module asks for one.
 */
class SurfaceActions(
    /** The module these actions belong to, named on its forms. */
    val module: String,
    private val name: String,
    private val context: SurfaceContext,
    private val handle: SurfaceHandle,
    private val run: (suspend () -> Unit) -> Unit,
    private val open: (Route) -> Unit,
    private val callServer: suspend (String, JsonObject) -> ActionResult?,
) {
    var confirming by mutableStateOf<Pair<SurfaceAction, Map<String, JsonElement>>?>(null)
    var form by mutableStateOf<Block.Form?>(null)
    var menu by mutableStateOf<Triple<String, List<RowAction>, SurfaceAction?>?>(null)
    val notice = Notice()

    fun handle(a: SurfaceAction, values: Map<String, JsonElement>) {
        when (a.type) {
            "open_item" -> a.item_id?.let { open(Route.Title(it)) }
            "play" -> a.item_id?.let { open(Route.Player(it, null, fromStart = false)) }
            "open_surface" -> a.surface?.let { s -> open(page(s, a.params)) }
            // An action the module marks destructive is confirmed even when it gave no words for it.
            "invoke" -> if (a.confirm != null || a.destructive) {
                if (confirming == null) confirming = a to values
            } else {
                invoke(a, values)
            }
        }
    }

    private fun page(surface: String, params: Map<String, JsonElement>) =
        Route.Surface(module, surface, "", params.mapValues { it.value.paramText() }, context.itemId)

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
                notice.show(getString(if ((e as? ApiError)?.status == 429) Res.string.surface_too_many else Res.string.surface_failed))
                return@run
            }
            form = null
            when (result) {
                // An action said in a message has most often changed the page too: it is read again (304 if not).
                is ActionResult.Toast -> { notice.show(result.text); handle.reload() }
                ActionResult.Refresh, null -> handle.reload()
                is ActionResult.OpenSurface -> open(page(result.surface, result.params))
                is ActionResult.OpenItem -> open(Route.Title(result.itemId))
                is ActionResult.ShowForm -> form = result.form
            }
        }
    }
}

@Composable
private fun rememberSurfaceActions(module: String, name: String, context: SurfaceContext, handle: SurfaceHandle, owner: CoroutineScope?): SurfaceActions {
    val api = LocalSession.current.api
    val nav = LocalNav.current
    // A section's actions belong to its page: scrolled out of sight, what it was doing goes on.
    val own = rememberCoroutineScope()
    val scope = owner ?: own
    return remember(module, name, context, handle) {
        SurfaceActions(module, name, context, handle, run = { block -> scope.launch { block() } }, open = { nav.open(it) }) { action, body ->
            api?.surfaceAction(module, name, action, body)
        }
    }
}

/** Everything a host needs for one surface: what it reads, what its actions do, what its blocks share. */
private class Hosted(val handle: SurfaceHandle, val actions: SurfaceActions, val scope: SurfaceScope)

@Composable
private fun rememberHosted(
    module: String, name: String, initial: Map<String, String>, context: SurfaceContext, owner: CoroutineScope? = null,
): Hosted {
    var params by remember(module, name, context) { mutableStateOf(initial) }
    val handle = rememberSurface(module, name, params, context)
    val actions = rememberSurfaceActions(module, name, context, handle, owner)
    val scope = remember(handle, actions, params) {
        SurfaceScope(handle.patches, params, { k, v -> params = params + (k to v) }) { t, a, p -> actions.menu = Triple(t, a, p) }
    }
    return Hosted(handle, actions, scope)
}

/** A confirmation, a line saying what happened, a form, a row's actions: over the surface. */
@Composable
private fun SurfaceOverlays(actions: SurfaceActions, modifier: Modifier = Modifier) {
    actions.notice.Host(modifier)
    actions.confirming?.let { (a, _) ->
        Confirm(
            a.confirm ?: stringResource(Res.string.surface_confirm_destructive), fromModule(actions.module),
            stringResource(Res.string.surface_confirm), onConfirm = { actions.confirmed() }, onDismiss = { actions.confirming = null },
        )
    }
    actions.menu?.let { (title, list, primary) ->
        Sheet(onDismiss = { actions.menu = null }) {
            T(title, Type.Heading, maxLines = 2)
            Spacer(Modifier.height(Tok.Sp3))
            val all = buildList {
                if (primary != null && list.none { it.action == primary }) add(RowAction(stringResource(Res.string.surface_confirm), null, primary))
                addAll(list)
            }
            all.forEach { a ->
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(role = Role.Button) { actions.menu = null; actions.handle(a.action, emptyMap()) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(surfaceIcon(a.icon), size = 20.dp, tint = if (a.action.destructive) Tok.Danger else Tok.Text)
                    Spacer(Modifier.padding(start = Tok.Sp3))
                    T(a.label, Type.Body, if (a.action.destructive) Tok.Danger else Tok.Text, maxLines = 1)
                }
            }
        }
    }
    actions.form?.let { f ->
        Sheet(onDismiss = { actions.form = null }) {
            // A module's form, never the app's own: it says whose it is.
            T(fromModule(actions.module), Type.Small, Tok.TextMuted)
            Spacer(Modifier.height(Tok.Sp2))
            SurfaceBlock(f, actions::handle)
            Button(stringResource(Res.string.cancel), { actions.form = null }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        }
    }
}

/** A panel from the bottom edge; a touch outside or Back closes it. */
@Composable
private fun Sheet(onDismiss: () -> Unit, content: @Composable () -> Unit) {
    SystemBack(enabled = true, onBack = onDismiss)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null, onClick = onDismiss)
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.widthIn(max = 560.dp).fillMaxWidth().padding(Tok.Sp3).background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.verticalScroll(rememberScrollState()).padding(Tok.Sp5),
        ) { content() }
    }
}

/** A module's page: a tab of the bar, or one opened by another page of the same module ([back] then shows). */
@Composable
fun SurfacePage(module: String, name: String, label: String, params: Map<String, String>, itemId: String?, back: Boolean) {
    val context = remember(itemId) { SurfaceContext(itemId) }
    val h = rememberHosted(module, name, params, context)
    val nav = LocalNav.current
    CompositionLocalProvider(LocalSurface provides h.scope) {
        Box(Modifier.fillMaxSize()) {
            when (val s = h.handle.state) {
                SurfaceState.Loading -> CenteredSpinner()
                is SurfaceState.Failed -> T(
                    stringResource(Res.string.surface_unavailable), Type.Body, Tok.TextMuted,
                    Modifier.align(Alignment.Center).padding(Tok.Gutter),
                )
                is SurfaceState.Ready -> LazyColumn(
                    Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars),
                    contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, top = Tok.Sp2, bottom = Tok.Sp10),
                ) {
                    item(key = "head") {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            if (back) IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                            // A page that opens on its own header needs no title above it.
                            if (s.doc.blocks.firstOrNull() !is Block.Header) T(s.doc.title ?: label, Type.Title, maxLines = 2)
                        }
                        // A module's page looks like the app's: it says whose it is, so it cannot pass for the app.
                        T(fromModule(module), Type.Small, Tok.TextMuted)
                        if (s.doc.stale) T(stringResource(Res.string.surface_stale), Type.Small, Tok.TextMuted)
                        Spacer(Modifier.height(Tok.Sp3))
                    }
                    if (s.doc.blocks.isEmpty()) item(key = "empty") { T(stringResource(Res.string.surface_nothing), Type.Body, Tok.TextMuted) }
                    s.doc.blocks.forEachIndexed { i, b -> item(key = "b$i") { SurfaceBlock(b, h.actions::handle) } }
                }
            }
            SurfaceOverlays(h.actions, Modifier.align(Alignment.BottomCenter))
        }
    }
}

/**
 * A surface inside another page: a section of a title's page, under its label. Overlays are drawn by [host], at the
 * page's level, so that they cover the whole screen.
 */
@Composable
fun SurfaceSection(ref: SurfaceRef, context: SurfaceContext, host: SurfaceOverlayHost) {
    val h = rememberHosted(ref.module, ref.name, emptyMap(), context, host.scope)
    SideEffect { host.register(ref, h.actions) }
    val s = h.handle.state as? SurfaceState.Ready ?: return
    if (s.doc.blocks.isEmpty()) return
    CompositionLocalProvider(LocalSurface provides h.scope) {
        Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter).padding(top = Tok.Sp6)) {
            // A module that opens on its own heading needs no label above it.
            val first = s.doc.blocks.first()
            if (!(first is Block.Header || (first is Block.Section && first.title != null))) {
                T(s.doc.title ?: ref.label, Type.Large)
                Spacer(Modifier.height(Tok.Sp3))
            }
            s.doc.blocks.forEach { SurfaceBlock(it, h.actions::handle) }
        }
    }
}

val LocalSurfaceOverlays = staticCompositionLocalOf<SurfaceOverlayHost?> { null }

/**
 * A row of the home page: the cards the module offers, each opening what it leads to; a module that gives no cards
 * shows its blocks under its label.
 */
@Composable
fun HomeSurface(ref: SurfaceRef) {
    val context = remember { SurfaceContext() }
    val h = rememberHosted(ref.module, ref.name, emptyMap(), context)
    val s = h.handle.state as? SurfaceState.Ready ?: return
    if (s.doc.blocks.isEmpty()) return
    CompositionLocalProvider(LocalSurface provides h.scope) {
        Column(Modifier.fillMaxWidth().padding(top = Tok.Sp6)) {
            T(s.doc.title ?: ref.label, Type.Large, modifier = Modifier.padding(horizontal = Tok.Gutter))
            Spacer(Modifier.height(Tok.Sp3))
            val offers = homeOffers(s.doc.blocks)
            if (offers.isNotEmpty()) {
                LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                    items(offers, key = { it.key }) { o ->
                        Column(
                            Modifier.width(200.dp).clickable(enabled = o.action != null, role = Role.Button, onClickLabel = o.title) {
                                o.action?.let { h.actions.handle(it, emptyMap()) }
                            },
                        ) {
                            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(Tok.RMd)) {
                                Art(o.imageUrl?.let { artUrl(LocalSession.current.server.orEmpty(), it, 0) }, Modifier.fillMaxSize())
                            }
                            Spacer(Modifier.height(Tok.Sp2))
                            T(o.title, Type.Small, Tok.TextSecondary, maxLines = 1)
                            o.subtitle?.let { T(it, Type.Caption, Tok.TextDim, maxLines = 1) }
                        }
                    }
                }
            } else {
                Column(Modifier.padding(horizontal = Tok.Gutter)) { s.doc.blocks.forEach { SurfaceBlock(it, h.actions::handle) } }
            }
        }
    }
}

/**
 * A surface in a panel of the player (placement player): its title, then its blocks, read at the moment the panel
 * opened. Its confirmations and sheets are drawn by [host], over the whole player.
 */
@Composable
fun SurfacePanel(ref: SurfaceRef, context: SurfaceContext, host: SurfaceOverlayHost) {
    val h = rememberHosted(ref.module, ref.name, emptyMap(), context, host.scope)
    SideEffect { host.register(ref, h.actions) }
    CompositionLocalProvider(LocalSurface provides h.scope) {
        Column(Modifier.fillMaxWidth()) {
            val s = h.handle.state
            T((s as? SurfaceState.Ready)?.doc?.title ?: ref.label, Type.Heading, maxLines = 2)
            Spacer(Modifier.height(Tok.Sp3))
            when (s) {
                SurfaceState.Loading -> Spinner()
                is SurfaceState.Failed -> T(stringResource(Res.string.surface_unavailable), Type.Body, Tok.TextMuted)
                is SurfaceState.Ready ->
                    if (s.doc.blocks.isEmpty()) T(stringResource(Res.string.surface_nothing), Type.Body, Tok.TextMuted)
                    else s.doc.blocks.forEach { SurfaceBlock(it, h.actions::handle) }
            }
        }
    }
}

/** Where the sections of one page draw their confirmations, sheets and messages: over the whole page. */
class SurfaceOverlayHost(val scope: CoroutineScope) {
    private val hosted = mutableStateMapOf<String, SurfaceActions>()

    fun register(ref: SurfaceRef, actions: SurfaceActions) {
        val key = ref.module + "/" + ref.name
        if (hosted[key] !== actions) hosted[key] = actions
    }

    @Composable
    fun Host(modifier: Modifier = Modifier) {
        hosted.values.forEach { SurfaceOverlays(it, modifier) }
    }
}
