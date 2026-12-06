package dev.protoflix.tv.ui.screens



import dev.protoflix.tv.ui.design.liveArrival
import dev.protoflix.tv.ui.design.arrivingOf
import dev.protoflix.tv.ui.design.ArrivalOverlay
import android.view.KeyEvent as NativeKey
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Art
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.ResumeEntry
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.core.surfaces.homeOffers
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalRailFocus
import dev.protoflix.tv.ui.LocalRailOpen
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.BadgeRow
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.MetaLine
import dev.protoflix.tv.ui.design.ProgressFoot
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.fadeStart
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusKey
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.rememberLoad
import dev.protoflix.tv.ui.surfaces.ModuleOrigin
import dev.protoflix.tv.ui.surfaces.SurfaceContext
import dev.protoflix.tv.ui.surfaces.SurfaceHandle
import dev.protoflix.tv.ui.surfaces.SurfaceOverlays
import dev.protoflix.tv.ui.surfaces.rememberSurfaceActions
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay

/*
 * Les étages. Each row of the home owns the whole screen, and up and down change floor in one press.
 * Focus never travels here: the page holds it once and answers the remote itself, so a press costs
 * one state change, not a focus search, and holding a direction stays fluid on the smallest chipset.
 */

data class FloorEntry(
    val item: Item,
    val title: String,
    val subtitle: String? = null,
    val resume: ResumeEntry? = null,
    /** What the image and the tone come from: an episode's series when it has one. */
    val detailId: String = item.id,
    /** A module's offer (ADR 0030): what OK does, and which surface it comes from. */
    val action: SurfaceAction? = null,
    val surface: SurfaceRef? = null,
)

/** A floor of the home: the app's own, named by [label], or a module's, named by [text]. */
data class Floor(val id: String, val label: Int, val entries: List<FloorEntry>, val text: String? = null)

/** An entry made for a module's card that names no catalogue title: no record to ask the server for. */
private const val MODULE_ENTRY = "module:"

private val HomeShade = Shade(rightIndex = true, openSky = true)

@Stable
internal class HomePlace {
    var floor by mutableIntStateOf(0)
    var direction by mutableIntStateOf(0)
    val index = mutableStateMapOf<String, Int>()

    /** New titles came in: the remote stays on the title it was on, wherever that title now is. */
    fun follow(old: List<Floor>, new: List<Floor>) {
        val onFloor = old.getOrNull(floor)?.id
        for (f in old) {
            val on = f.entries.getOrNull(index[f.id] ?: 0)?.item?.id ?: continue
            val at = new.firstOrNull { it.id == f.id }?.entries?.indexOfFirst { it.item.id == on } ?: continue
            if (at >= 0) index[f.id] = at
        }
        new.indexOfFirst { it.id == onFloor }.takeIf { it >= 0 }?.let { floor = it }
    }
}

private suspend fun loadFloors(api: dev.protoflix.core.api.Api): List<Floor> = coroutineScope {
    val films = async { runCatching { api.items(kind = "movie", sort = "added_desc", limit = 24).items } }
    val shows = async { runCatching { api.items(kind = "series", sort = "added_desc", limit = 24).items } }
    // A server that answers neither is not an empty one: the page says it could not load, and offers to ask again
    // (2026-11-28, a restart of the server showed « Aucun titre pour l'instant »).
    films.await().exceptionOrNull()?.let { e -> if (shows.await().isFailure) throw e }
    val movies = films.await().getOrDefault(emptyList())
    val series = shows.await().getOrDefault(emptyList())
    val resume = async { runCatching { api.resume() }.getOrDefault(emptyList()) }
    val fourK = async { runCatching { api.items(quality = "2160p", sort = "added_desc", limit = 16).items }.getOrDefault(emptyList()) }
    val list = async { runCatching { api.myList().items }.getOrDefault(emptyList()) }
    val modules = async { runCatching { moduleFloors(api) }.getOrDefault(emptyList()) }

    val m = movies; val s = series
    // As on the web: the newest films and series, those with an image first. The floor is the home's showcase: once
    // three have a picture, one without (a trial clip, a file not yet matched) waits in its own row instead.
    val newest = (m.take(6) + s.take(4)).sortedByDescending { it.backdrop != null }
    val pictured = newest.filter { it.backdrop != null }
    val hero = (if (pictured.size >= 3) pictured else newest).take(7)
    buildList {
        fun add(id: String, label: Int, items: List<Item>) {
            if (items.isNotEmpty()) add(Floor(id, label, items.map { FloorEntry(it, it.title) }))
        }
        add("hero", R.string.floor_featured, hero)
        val r = resume.await()
        if (r.isNotEmpty()) add(Floor("resume", R.string.floor_resume, r.map { e ->
            FloorEntry(e.item, e.parent_title ?: e.item.title, episodeLine(e), e, e.parent_id ?: e.item.id)
        }))
        add("movies", R.string.floor_recent_movies, m)
        add("series", R.string.floor_recent_series, s)
        add("4k", R.string.floor_4k, fourK.await())
        add("list", R.string.floor_list, list.await())
        modules.await().forEach { add(it) }
    }
}

/**
 * The modules' home rows the administrator shows on the TV, after the app's own floors. A card that leads to a
 * catalogue title is that title, with its picture, logo and synopsis; another shows what the module gave.
 */
private suspend fun moduleFloors(api: dev.protoflix.core.api.Api): List<Floor> {
    ModuleSurfaces.ensure(api)
    return ModuleSurfaces.at(Placement.HOME).mapNotNull { s ->
        val doc = runCatching { api.surface(s.module, s.name, emptyMap(), null)?.first }.getOrNull() ?: return@mapNotNull null
        val entries = homeOffers(doc.blocks).map { o ->
            val id = o.itemId ?: "$MODULE_ENTRY${s.module}.${s.name}.${o.key}"
            val art = o.imageUrl?.let { listOf(Art("backdrop", it)) }.orEmpty()
            FloorEntry(Item(id = id, kind = if (o.itemId != null) "title" else "module", title = o.title, artwork = art), o.title, o.subtitle, null, id, o.action, s)
        }
        if (entries.isEmpty()) null else Floor("m:${s.module}.${s.name}", 0, entries, doc.title ?: s.label)
    }
}

private fun episodeLine(e: ResumeEntry): String? {
    if (e.parent_title == null) return null
    val number = listOfNotNull(e.season_number?.let { "S$it" }, e.item.index_number?.let { "É$it" }).joinToString(" ")
    return listOf(number, e.item.title.takeUnless { e.item.untitled }.orEmpty()).filter { it.isNotBlank() }.joinToString(" · ")
}

@Composable
fun HomeScreen() {
    val session = LocalSession.current
    val loaded by rememberLoad("home", TITLES_REFRESH_MS) { loadFloors(session.api!!) }
    when (val l = loaded) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> if (l.value.isEmpty()) {
            EmptyState(Icons.Film, stringResource(R.string.home_empty_title), stringResource(R.string.home_empty_text), Modifier.padding(start = Tok.PageStart))
        } else Floors(l.value)
    }
}

@Composable
private fun Floors(floors: List<Floor>) {
    val nav = LocalNav.current
    val fx = LocalEffects.current
    val entry = LocalEntry.current
    val rail = LocalRailFocus.current
    val railOpen = LocalRailOpen.current.value
    var floorsFocused by remember { mutableStateOf(true) }
    val place = remember { entry.keep("home") { HomePlace() } }
    val shown = remember { arrayOf(floors) }
    if (shown[0] !== floors) {
        place.follow(shown[0], floors)
        shown[0] = floors
    }

    val floorIndex = place.floor.coerceIn(0, floors.lastIndex)
    val floor = floors[floorIndex]
    val itemIndex = (place.index[floor.id] ?: 0).coerceIn(0, floor.entries.lastIndex)
    val current = floor.entries[itemIndex]

    // A module's card does what its module says; the rest opens as always.
    val moduleSurface = current.surface
    val moduleActions = moduleSurface?.let { s -> rememberSurfaceActions(s.module, s.name, SurfaceContext(), remember(s) { SurfaceHandle() }) }
    fun open(e: FloorEntry) {
        when {
            e.surface != null -> e.action?.let { a -> moduleActions?.handle(a, emptyMap()) }
            e.resume != null -> nav.push(Screen.Player(e.item.id, e.resume.parent_id))
            else -> nav.push(Screen.Title(e.item.id))
        }
    }

    // The title's full record, for its synopsis and logo, asked for only once the remote rests on it.
    val session = LocalSession.current
    var settled by remember { mutableStateOf(current.detailId) }
    LaunchedEffect(current.detailId) { delay(280); settled = current.detailId }
    val detail by rememberLoad("detail:$settled") { if (settled.startsWith(MODULE_ENTRY)) null else session.api!!.detail(settled) }
    val record = (detail as? Load.Ready)?.value?.takeIf { it.id == current.detailId }

    val backdrop: Art? = current.item.backdrop ?: record?.backdrop
    val colour = rememberTitleColor(current.detailId, backdrop)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral

    Preload(floors, floorIndex, place)

    CompositionLocalProvider(LocalTone provides tone) {
        Box(
            Modifier
                .fillMaxSize()
                .onFocusChanged { floorsFocused = it.isFocused }
                .focusKey("floors", default = true)
                .onPreviewKeyEvent { event ->
                    // A module's confirmation or form takes the remote while it is open.
                    if (event.type != KeyEventType.KeyDown || moduleActions?.confirming != null || moduleActions?.form != null) {
                        false
                    } else when (event.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_DPAD_LEFT ->
                            if (itemIndex > 0) { place.index[floor.id] = itemIndex - 1; true }
                            else { runCatching { rail.requestFocus() }; true }
                        NativeKey.KEYCODE_DPAD_RIGHT -> {
                            if (itemIndex < floor.entries.lastIndex) place.index[floor.id] = itemIndex + 1
                            true
                        }
                        NativeKey.KEYCODE_DPAD_DOWN -> {
                            if (floorIndex < floors.lastIndex) { place.direction = 1; place.floor = floorIndex + 1 }
                            true
                        }
                        NativeKey.KEYCODE_DPAD_UP -> {
                            if (floorIndex > 0) { place.direction = -1; place.floor = floorIndex - 1 }
                            true
                        }
                        NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_NUMPAD_ENTER -> {
                            if (event.nativeKeyEvent.repeatCount == 0) open(current)
                            true
                        }
                        NativeKey.KEYCODE_MEDIA_PLAY, NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> {
                            if (current.surface != null) open(current)
                            else if (current.item.kind == "movie" || current.resume != null) nav.push(Screen.Player(current.item.id, current.resume?.parent_id))
                            else nav.push(Screen.Title(current.item.id))
                            true
                        }
                        else -> false
                    }
                }
                .focusable(),
        ) {
            Scene(SceneImage(current.detailId, backdrop?.url), tone.ground, HomeShade, Modifier.fillMaxSize())

            // The rail opens over the picture alone: copy and strip step aside rather than show through its shade.
            val aside by animateFloatAsState(if (railOpen) 0f else 1f, tween(fx.dur(Tok.DurFast)), label = "aside")
            FloorCopy(
                current, record, floor.id, place.direction,
                Modifier.align(Alignment.BottomStart).padding(start = Tok.PageStart, bottom = 256.dp)
                    .graphicsLayer { alpha = aside; compositingStrategy = CompositingStrategy.ModulateAlpha },
            )
            FloorIndex(floors, floorIndex, Modifier.align(Alignment.CenterEnd).padding(end = Tok.SafeX))
            // One strip for every floor: changing floor reuses its frames instead of building new ones.
            Strip(
                floor, itemIndex, place.direction, floorsFocused,
                Modifier.align(Alignment.BottomStart).padding(bottom = 36.dp)
                    .graphicsLayer { alpha = aside; compositingStrategy = CompositingStrategy.ModulateAlpha },
            )
            moduleActions?.let { SurfaceOverlays(it) }
        }
    }
}

/** What the next presses will want: neighbours on this floor, and the floors above and below. */
@Composable
private fun Preload(floors: List<Floor>, floorIndex: Int, place: HomePlace) {
    val fx = LocalEffects.current
    val context = LocalContext.current
    val base = LocalServerBase.current
    val floor = floors[floorIndex]
    val i = (place.index[floor.id] ?: 0)
    LaunchedEffect(floor.id, i) {
        delay(450)
        val near = buildList {
            floor.entries.getOrNull(i + 1)?.let(::add)
            floors.getOrNull(floorIndex + 1)?.let { f -> f.entries.getOrNull(place.index[f.id] ?: 0)?.let(::add) }
            floors.getOrNull(floorIndex - 1)?.let { f -> f.entries.getOrNull(place.index[f.id] ?: 0)?.let(::add) }
        }
        for (e in near) fetchSceneAhead(context, base, e.item.backdrop?.url, fx)
    }
}

@Composable
private fun FloorCopy(e: FloorEntry, record: dev.protoflix.core.api.Detail?, floorId: String, direction: Int, modifier: Modifier) {
    val fx = LocalEffects.current
    // The authored moment of a floor change: the copy comes in from the direction of travel.
    val arrive = remember(floorId, e.item.id) { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(floorId, e.item.id) { arrive.animateTo(1f, tween(if (fx.dissolves) 340 else 0, easing = Tok.EaseCine)) }
    val logo = e.item.logo ?: record?.logo

    Column(
        modifier
            .width(880.dp)
            .graphicsLayer {
                alpha = arrive.value
                translationY = (1f - arrive.value) * 26f * density * direction
                compositingStrategy = CompositingStrategy.ModulateAlpha
            },
        verticalArrangement = Arrangement.spacedBy(18.dp),
        horizontalAlignment = Alignment.Start,
    ) {
        if (logo != null) {
            Artwork(logo.url, e.item.id, ArtWidth.Logo, Modifier.heightIn(max = 132.dp).widthIn(max = 620.dp).height(132.dp).width(620.dp),
                scale = ContentScale.Fit, alignment = Alignment.BottomStart, drawnBehind = false)
        } else {
            T(e.title, Type.Display, maxLines = 2)
        }
        val known = record ?: null
        MetaLine(
            listOfNotNull(
                e.subtitle,
                (known?.year ?: e.item.year)?.toString().takeIf { e.subtitle == null },
                (known?.genres ?: e.item.genres).take(2).joinToString(", ").takeIf { e.subtitle == null },
                extent(e.item, LocalContext.current),
            ),
        )
        BadgeRow(e.item.badges.ifEmpty { known?.badges ?: emptyList() })
        // Same height with or without a record: the buttons never jump between titles.
        Box(Modifier.height(74.dp)) {
            T(record?.synopsis.orEmpty(), Type.Body, Tok.Text.copy(alpha = 0.9f), maxLines = 2)
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
            when {
                e.surface != null -> {
                    when (e.action?.type) {
                        null -> Unit
                        "play" -> OkHint(stringResource(R.string.action_play), SolidIcons.Play)
                        "open_item" -> OkHint(stringResource(R.string.action_more), Icons.Info)
                        else -> OkHint(stringResource(R.string.action_open), Icons.ChevronRight)
                    }
                    // A module's card says whose it is, as its pages do.
                    ModuleOrigin(e.surface.module)
                }
                else -> OkHint(if (e.resume != null) stringResource(R.string.action_resume) else stringResource(R.string.action_more), if (e.resume != null) SolidIcons.Play else Icons.Info)
            }
            if (e.resume == null && e.surface == null && e.item.kind == "movie") {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Icon(SolidIcons.Play, 22.dp, Tok.TextMuted)
                    T(stringResource(R.string.hint_play_key), Type.Small, Tok.TextMuted)
                }
            }
        }
    }
}

/** The action the OK key will take. A plain pill: the page's one focus mark is on the strip's frame. */
@Composable
internal fun OkHint(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector) {
    val tone = LocalTone.current
    Row(
        Modifier
            .clip(Tok.RPill)
            .background(tone.fill)
            .height(64.dp)
            .padding(start = 26.dp, end = 34.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Icon(icon, 26.dp, Color.White)
        T(label, Type.Label.copy(fontWeight = FontWeight.SemiBold), Color.White, maxLines = 1)
    }
}

/** The lift's indicator: the current floor large, the others dim, the whole list moving to keep it centred. */
@Composable
private fun FloorIndex(floors: List<Floor>, current: Int, modifier: Modifier) {
    val fx = LocalEffects.current
    val stepPx = 58f
    val travel by animateFloatAsState(stepPx * (floors.size / 2f - 0.5f - current), tween(fx.dur(Tok.DurEnter), easing = Tok.EaseCine), label = "index")
    val at by rememberUpdatedState(current)
    // Its motion runs in the layer alone. Each label is laid out once in both its looks and one is shown:
    // a floor change moves two layers and lays out no text.
    Column(modifier.graphicsLayer { translationY = travel * density }, horizontalAlignment = Alignment.End) {
        floors.forEachIndexed { i, f ->
            key(f.id) {
                val whenHere = remember(i) { Modifier.graphicsLayer { alpha = if (at == i) 1f else 0f } }
                val elsewhere = remember(i) { Modifier.graphicsLayer { alpha = if (at == i) 0f else 1f } }
                Box(Modifier.height(58.dp), contentAlignment = Alignment.CenterEnd) {
                    val name = f.text ?: stringResource(f.label)
                    T(name, Type.Label.copy(fontWeight = FontWeight.Normal), Tok.TextSecondary, elsewhere, maxLines = 1)
                    T(name, Type.H2, Tok.Text, whenHere, maxLines = 1)
                }
            }
        }
    }
}

private val StripGap = 20.dp
private val StripStep = 300.dp + StripGap

/** The strip stops following at the last titles: the screen stays full rather than emptying to the right. */
private const val StripFramesAtEnd = 5

/** The strip's place and its motions, written outside composition so a frame of them recomposes nothing. */
@Stable
private class StripMotion(var floor: String, var first: Int, rise: Float) {
    var rise by mutableFloatStateOf(rise)
    var slide by mutableFloatStateOf(0f)
}

/** The titles of this floor, the one under the remote lit and ringed, moved to the same place on every press. */
@Composable
private fun Strip(floor: Floor, index: Int, direction: Int, focused: Boolean, modifier: Modifier) {
    val fx = LocalEffects.current
    // The list jumps once per press and its layer carries the eye there, so a frame of the slide measures nothing.
    val first = (index - 1).coerceAtMost(floor.entries.size - StripFramesAtEnd).coerceAtLeast(0)
    val step = with(LocalDensity.current) { StripStep.toPx() }
    val bleed = if (fx.focusMotion) StripStep else 0.dp
    val list = rememberLazyListState(initialFirstVisibleItemIndex = first)
    val motion = remember { StripMotion(floor.id, first, if (fx.dissolves) 1f else 0f) }
    SideEffect {
        // Before this frame's measure: no frame ever shows the new list at the old place.
        if (motion.floor != floor.id) {
            motion.floor = floor.id
            motion.first = first
            motion.slide = 0f
            motion.rise = if (fx.dissolves) 1f else 0f
            list.requestScrollToItem(first)
        } else if (motion.first != first) {
            if (fx.focusMotion) motion.slide = (motion.slide + (first - motion.first) * step).coerceIn(-step, step)
            motion.first = first
            list.requestScrollToItem(first)
        }
    }
    LaunchedEffect(floor.id) {
        if (motion.rise != 0f) animate(motion.rise, 0f, animationSpec = tween(420, easing = Tok.EaseCine)) { v, _ -> motion.rise = v }
    }
    LaunchedEffect(floor.id, first) {
        if (motion.slide != 0f) animate(motion.slide, 0f, animationSpec = tween(Tok.Dur, easing = Tok.EaseCine)) { v, _ -> motion.slide = v }
    }
    LazyRow(
        modifier
            // Wider than the screen by a frame each side: what the slide brings in is already there.
            // The frame kept ready on the left for the slide stays out from under the rail.
            .fadeStart(Tok.RailWidth, Tok.PageStart - Tok.RailWidth, origin = bleed) { first > 0 || motion.slide != 0f }
            .requiredWidth(1920.dp + bleed * 2)
            .graphicsLayer {
                translationX = motion.slide
                translationY = motion.rise * 40f * density * direction
                alpha = 1f - motion.rise
                compositingStrategy = CompositingStrategy.ModulateAlpha
            },
        state = list,
        userScrollEnabled = false,
        contentPadding = PaddingValues(start = Tok.PageStart + bleed, end = 640.dp, top = 22.dp, bottom = 22.dp),
        horizontalArrangement = Arrangement.spacedBy(StripGap),
    ) {
        itemsIndexed(floor.entries, key = { _, e -> e.item.id }, contentType = { _, _ -> "frame" }) { i, e ->
            StripFrame(e, i == index, focused)
        }
    }
}

@Composable
private fun StripFrame(e: FloorEntry, selected: Boolean, focused: Boolean) {
    val fx = LocalEffects.current
    val lit by animateFloatAsState(if (selected) 1f else 0.5f, tween(fx.dur(Tok.DurFast)), label = "lit")
    val grow by animateFloatAsState(if (selected && focused && fx.focusMotion) 1.06f else 1f, tween(fx.dur(Tok.Dur), easing = Tok.EaseCine), label = "grow")
    Box(
        Modifier
            .size(width = 300.dp, height = 169.dp)
            .graphicsLayer {
                scaleX = grow; scaleY = grow; alpha = 0.4f + 0.6f * lit
                compositingStrategy = CompositingStrategy.ModulateAlpha
            }
            // The app's one focus mark, only while the remote is really here (not while the rail is open).
            .focusRing({ selected && focused }, 14.dp),
    ) {
        Box(Modifier.fillMaxSize().clip(Tok.RMd)) {
            Artwork(e.item.backdrop?.url ?: e.item.poster?.url, e.item.id, ArtWidth.Small, Modifier.fillMaxSize())
            val p = e.resume?.let { if (it.duration_ms > 0) it.position_ms.toFloat() / it.duration_ms else 0f } ?: 0f
            if (p > 0f) ProgressFoot(p, Modifier.align(Alignment.BottomStart))
            liveArrival(e.item.id, e.item.availability, e.item.arrival)?.let { ArrivalOverlay(it.percent, 64.dp) }
        }
    }
}
