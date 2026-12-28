package dev.protoflix.tv.ui.screens

import dev.protoflix.tv.ui.design.shownTitle
import dev.protoflix.tv.ui.design.liveArrival
import dev.protoflix.tv.ui.design.arrivingOf
import dev.protoflix.tv.ui.design.ArrivalLine
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Credit
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Track
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Replies
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.BadgeRow
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.IconButton
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.MetaLine
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.player.languageName
import dev.protoflix.tv.ui.rememberLoad
import dev.protoflix.tv.ui.surfaces.LocalSurface
import dev.protoflix.tv.ui.surfaces.SurfaceColumn
import dev.protoflix.tv.ui.surfaces.ModuleOrigin
import dev.protoflix.tv.ui.surfaces.SurfaceContext
import dev.protoflix.tv.ui.surfaces.SurfaceOverlays
import dev.protoflix.tv.ui.surfaces.SurfacePanelContent
import dev.protoflix.tv.ui.surfaces.SurfaceState
import dev.protoflix.tv.ui.surfaces.rememberSurface
import dev.protoflix.tv.ui.surfaces.rememberSurfaceActions
import dev.protoflix.tv.ui.surfaces.rememberSurfaceScope
import dev.protoflix.tv.ui.surfaces.surfaceIcon
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/* The title's page: its image, what it is, and the one button that starts it, under focus from the first frame. */

@Composable
fun TitleScreen(id: String) {
    val session = LocalSession.current
    val loaded by rememberLoad("detail:$id") { session.api!!.detail(id) }
    // While it downloads (ADR 0048), its percentage and the moment it has arrived come in by themselves: the page
    // asked again every 5 s, until it no longer arrives (the viewer had to leave and come back, 2026-11-11).
    var fresh by remember(id) { mutableStateOf<Detail?>(null) }
    val shown = fresh ?: (loaded as? Load.Ready)?.value
    val arriving = shown != null && (shown.availability == "arriving" || shown.version?.availability == "arriving")
    LaunchedEffect(id, arriving) {
        while (arriving) {
            delay(5_000)
            runCatching { session.api!!.detail(id) }.getOrNull()?.let { fresh = it }
        }
    }
    // Once per page: the server's forecast for a playback from here, which wakes its graphics card if the plan uses it
    // (a sleeping RTX costs ~1.6 s on the first segment). Its answer is not needed; a failure says nothing.
    val playable = (loaded as? Load.Ready)?.value?.takeIf { it.version != null }
    val context = androidx.compose.ui.platform.LocalContext.current
    LaunchedEffect(id, playable != null) {
        val d = playable ?: return@LaunchedEffect
        runCatching {
            val caps = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.Default) { dev.protoflix.core.playback.DeviceCaps.detect(context) }
            session.api?.planPreview(dev.protoflix.core.api.SessionRequest(item_id = d.id, version_id = d.version?.id, capabilities = dev.protoflix.tv.ui.player.tvCapabilities(caps)))
        }
    }
    when (val l = loaded) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> Title(fresh ?: l.value)
    }
}

/** The first trailer this TV can show, in the viewer's language if there is one: a kept file here, a video in the YouTube app. */
@Composable
private fun trailerAction(d: Detail): Pair<String, () -> Unit>? {
    val nav = LocalNav.current
    val context = LocalContext.current
    val kept = stringResource(R.string.title_trailer)
    val video = stringResource(R.string.title_trailer_youtube)
    return remember(d.trailers) {
        d.trailers.firstNotNullOfOrNull { t ->
            val file = t.stream_url
            val watch = t.youtube_key?.let { android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse("https://www.youtube.com/watch?v=$it")) }
            when {
                file != null -> kept to { nav.push(Screen.Clip(file, d.title)) }
                watch != null && context.packageManager.resolveActivity(watch, 0) != null -> video to { runCatching { context.startActivity(watch) }; Unit }
                else -> null
            }
        }
    }
}

private val SERIES_HERO = 296.dp

/**
 * The page moves only as far as what the remote reached needs. Left to itself on a TV, a long page pulls each focus
 * to a third of the screen, and the title, the synopsis and the episode's text would leave it.
 */
@OptIn(ExperimentalFoundationApi::class)
private object NearestInView : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        val margin = containerSize * 0.06f
        val above = offset - margin
        val below = offset + size + margin - containerSize
        return when {
            above < 0 && below > 0 -> 0f
            above < 0 -> above
            below > 0 -> below
            else -> 0f
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Title(d: Detail) {
    val nav = LocalNav.current
    val session = LocalSession.current
    val fx = LocalEffects.current
    val context = LocalContext.current
    val resources = LocalResources.current
    val scope = rememberCoroutineScope()
    val api = session.api!!

    val colour = rememberTitleColor(d.id, d.backdrop)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral
    val scroll = rememberScrollState()
    // The episode under the remote takes the top of the page; its picture and its text wait for the remote to rest.
    var onEpisode by remember { mutableStateOf<Item?>(null) }
    var restedOn by remember { mutableStateOf<Item?>(null) }
    LaunchedEffect(onEpisode?.id) {
        if (onEpisode != null) delay(280)
        restedOn = onEpisode
    }

    val isSeries = d.kind == "series"
    val seasons by rememberLoad("children:${d.id}") { if (isSeries) api.children(d.id).items else emptyList() }
    val seasonList = (seasons as? Load.Ready)?.value.orEmpty()
    var season by remember(d.id) { mutableStateOf<Item?>(null) }
    val activeSeason = season ?: seasonList.firstOrNull()
    val episodes by rememberLoad("children:${activeSeason?.id}") { activeSeason?.let { api.children(it.id).items } ?: emptyList() }
    val episodeList = (episodes as? Load.Ready)?.value.orEmpty()

    // In my list? The server is the source; toggled optimistically and restored on refusal.
    val listState by rememberLoad("my-list") { api.myList().items }
    var inList by remember(d.id, listState) { mutableStateOf((listState as? Load.Ready)?.value?.any { it.id == d.id } == true) }

    var synopsisCut by remember(d.id) { mutableStateOf(false) }
    var showSummary by remember(d.id) { mutableStateOf(false) }
    var surfacePanel by remember(d.id) { mutableStateOf<SurfaceRef?>(null) }
    BackHandler(showSummary) { showSummary = false }

    val started = d.progress?.takeIf { !it.completed && it.position_ms > 0 }
    val next = d.next_episode_id ?: episodeList.firstOrNull()?.id
    val play: (Boolean) -> Unit = { fromStart ->
        if (isSeries) next?.let { nav.push(Screen.Player(it, d.id, fromStart)) } else nav.push(Screen.Player(d.id, null, fromStart))
    }

    CompositionLocalProvider(LocalTone provides tone) {
        Box(Modifier.fillMaxSize()) {
            val shown = restedOn?.takeIf { it.backdrop != null }
            Scene(SceneImage(shown?.id ?: d.id, shown?.backdrop?.url ?: d.backdrop?.url), tone.ground, Shade(leftStop = 0.72f, bottom = 0.5f), Modifier.fillMaxSize(), settleMs = 0)
            // Further down the page, the picture steps back behind what is read there.
            Box(Modifier.fillMaxSize().graphicsLayer { alpha = (scroll.value / 700f).coerceIn(0f, 0.86f) }.background(Tok.Bg))

            val rowSpec = LocalBringIntoViewSpec.current
            CompositionLocalProvider(LocalBringIntoViewSpec provides NearestInView) {
            Column(Modifier.fillMaxSize().fadeEdges(top = 72.dp, showTop = { scroll.value > 0 }).verticalScroll(scroll)) {
                Spacer(Modifier.height(if (isSeries) 180.dp else 280.dp))
                Column(Modifier.padding(start = Tok.PageStart).width(1040.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
                    val logo = d.logo
                    if (logo != null) Artwork(logo.url, d.id, ArtWidth.Logo, Modifier.height(140.dp).width(640.dp), scale = ContentScale.Fit, alignment = Alignment.BottomStart, drawnBehind = false)
                    else T(d.title, Type.Display, maxLines = 2)
                    // A series keeps this block's height whatever fills it: the buttons and the episodes below never move.
                    Box(if (isSeries) Modifier.height(SERIES_HERO) else Modifier, contentAlignment = Alignment.BottomStart) {
                    val episode = onEpisode
                    if (episode != null) {
                        EpisodeHero(episode, activeSeason, restedOn?.id)
                    } else Column(verticalArrangement = Arrangement.spacedBy(20.dp)) {
                    MetaLine(
                        listOfNotNull(
                            d.year?.toString(), d.genres.take(3).joinToString(", "), d.age_rating?.takeIf { it != "all" },
                            if (isSeries) d.child_count?.let { context.resources.getQuantityString(R.plurals.seasons, it, it) }
                            else d.duration_ms?.let { formatDuration(context, it) },
                            // From another ProtoFlix (ADR 0050): whose.
                            d.origin?.peer_name?.takeIf { it.isNotBlank() }?.let { resources.getString(R.string.shared_by, it) },
                        ),
                    )
                    d.origin?.takeIf { it.offline && it.peer_name.isNotBlank() }?.let { T(stringResource(R.string.shared_offline_help, it.peer_name), Type.Small, Tok.TextSecondary, maxLines = 2) }
                    BadgeRow(d.badges)
                    // Still downloading: how far, and when it can be watched without waiting (ADR 0048).
                    d.version?.let { v -> arrivingOf(v.availability, v.arrival) }?.let { ArrivalLine(it) }
                    d.synopsis?.let {
                        BasicText(
                            it, Modifier.width(880.dp), Type.Body.copy(color = Tok.Text.copy(alpha = 0.92f)),
                            overflow = TextOverflow.Ellipsis, maxLines = 4,
                            onTextLayout = { layout -> synopsisCut = layout.hasVisualOverflow },
                        )
                    }
                    TrackLine(d.version?.audio, d.version?.subtitles)
                    val cast = d.credits.filter { it.role == "actor" || it.role == "cast" }.take(4).map { it.name }
                    if (cast.isNotEmpty()) T(stringResource(R.string.title_with, cast.joinToString(", ")), Type.Small, Tok.TextMuted, maxLines = 1)
                    // Who made it, the web's way: one line per set of roles, the first two.
                    val makers = remember(d.credits) { dev.protoflix.core.api.makerLines(d.credits).take(2) }
                    makers.forEach { line ->
                        T(resources.getString(R.string.maker_line, makerLabel(context, line.roles), line.people.take(3).joinToString(", ") { it.name }), Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                    }
                    }
                    Spacer(Modifier.height(4.dp))
                    // The buttons may be wider than the text above them: none of them is ever squeezed out.
                    Row(Modifier.wrapContentWidth(Alignment.Start, unbounded = true).onFocusChanged { if (it.hasFocus) scope.launch { scroll.animateScrollTo(0) } }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        Button(
                            stringResource(if (started != null || d.next_episode_id != null) R.string.action_resume else R.string.action_play),
                            icon = SolidIcons.Play, kind = ButtonKind.Primary, key = "play", default = true,
                        ) { play(false) }
                        if (started != null) Button(stringResource(R.string.action_restart), icon = Icons.RotateCcw, key = "restart") { play(true) }
                        ModuleSurfaces.at(Placement.TITLE_ACTION).forEach { s ->
                            Button(s.label, icon = surfaceIcon(s.icon, s.icon_paths), key = "surface:${s.module}.${s.name}") { surfacePanel = s }
                        }
                        trailerAction(d)?.let { (label, open) -> Button(label, icon = Icons.Clapperboard, key = "trailer", onClick = open) }
                        if (synopsisCut) Button(stringResource(R.string.title_summary), icon = Icons.Info, key = "summary") { showSummary = true }
                        // The same work elsewhere (ADR 0050): here, or another ProtoFlix shares it too.
                        d.also.forEach { a ->
                            val label = a.origin?.peer_name?.let { stringResource(R.string.also_shared, it) } ?: stringResource(R.string.also_here)
                            Button(label, icon = Icons.Layers, kind = ButtonKind.Ghost, key = "also:${a.id}") { nav.push(Screen.Title(a.id)) }
                        }
                        IconButton(if (inList) Icons.Check else Icons.Plus, key = "list", on = inList) {
                            val was = inList
                            inList = !was
                            scope.launch {
                                try {
                                    if (was) api.removeFromList(d.id) else api.addToList(d.id)
                                    Replies.put("my-list", null)
                                } catch (_: Exception) {
                                    inList = was
                                }
                            }
                        }
                    }
                }

                if (isSeries && seasonList.isNotEmpty()) {
                    Spacer(Modifier.height(48.dp))
                    CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) {
                    LazyRow(
                        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        itemsIndexed(seasonList, key = { _, s -> s.id }) { _, s ->
                            Choice(s.id == activeSeason?.id, s.shownTitle().ifBlank { stringResource(R.string.title_season, s.index_number ?: 0) }, key = "season:${s.id}") { season = s }
                        }
                    }
                    Spacer(Modifier.height(34.dp))
                    LazyRow(
                        Modifier.onFocusChanged { if (!it.hasFocus) onEpisode = null },
                        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 18.dp, bottom = 40.dp),
                        horizontalArrangement = Arrangement.spacedBy(24.dp),
                    ) {
                        itemsIndexed(episodeList, key = { _, e -> e.id }, contentType = { _, _ -> "episode" }) { _, e ->
                            val p = e.progress
                            StillCard(
                                e.backdrop?.url, e.id,
                                listOfNotNull(e.index_number?.let { "$it." }, e.shownTitle()).joinToString(" "),
                                e.duration_ms?.let { formatDuration(context, it) },
                                key = "episode:${e.id}",
                                onFocus = { onEpisode = e },
                                arrival = liveArrival(e.id, e.availability, e.arrival),
                                progress = e.duration_ms.let { d ->
                                    if (p != null && d != null && d > 0) {
                                        if (p.completed) 1f else p.position_ms.toFloat() / d
                                    } else 0f
                                },
                            ) { nav.push(Screen.Player(e.id, d.id)) }
                        }
                    }
                    }
                }
                CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) { TitleShelves(d) }
            }
            }
            surfacePanel?.let { s ->
                BackHandler { surfacePanel = null }
                SidePanel { SurfacePanelContent(s.module, s.name, s.label, SurfaceContext(itemId = d.id)) }
            }
            if (showSummary) {
                SidePanel {
                    val focus = remember { FocusRequester() }
                    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
                    Column(Modifier.focusRequester(focus).focusable(), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                        T(d.title, Type.H2)
                        T(d.synopsis.orEmpty(), Type.Body, Tok.TextSecondary)
                    }
                }
            }
        }
    }
}

/** The episode the remote is on: what it is, in the place of what the series is. */
@Composable
private fun EpisodeHero(e: Item, season: Item?, restedId: String?) {
    val session = LocalSession.current
    val fx = LocalEffects.current
    val context = LocalContext.current
    val shown = remember(e.id) { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(e.id) { shown.animateTo(1f, tween(if (fx.dissolves) 240 else 0)) }
    val record by rememberLoad("detail:${restedId ?: e.id}") { session.api!!.detail(restedId ?: e.id) }
    val synopsis = (record as? Load.Ready)?.value?.takeIf { it.id == e.id }?.synopsis
    val line = listOfNotNull(
        season?.let { s -> s.shownTitle().ifBlank { stringResource(R.string.title_season, s.index_number ?: 0) } },
        e.index_number?.let { stringResource(R.string.player_episode, it) },
        e.duration_ms?.let { formatDuration(context, it) },
    ).joinToString(" · ")
    Column(Modifier.graphicsLayer { alpha = shown.value }, verticalArrangement = Arrangement.spacedBy(14.dp)) {
        T(line, Type.Label, Tok.TextSecondary, maxLines = 1)
        T(e.shownTitle(), Type.H2, maxLines = 2)
        synopsis?.takeIf { it.isNotBlank() }?.let { T(it, Type.Body, Tok.TextSecondary, modifier = Modifier.width(880.dp), maxLines = 5) }
    }
}

/** Under the page's actions, where to go from here: who is in it, its saga, and what looks like it. */
@Composable
private fun TitleShelves(d: Detail) {
    val nav = LocalNav.current
    val api = LocalSession.current.api!!
    // The modules' sections for this title, each under its own heading, before the page's shelves.
    ModuleSurfaces.at(Placement.TITLE).forEach { s -> TitleSurface(s, d.id) }
    val context = LocalContext.current
    // Each actor once, with every character they play; then the makers, each once, under their roles.
    val cast = remember(d.credits) { dev.protoflix.core.api.actorsOf(d.credits).take(24) }
    if (cast.isNotEmpty()) Shelf(stringResource(R.string.title_cast)) {
        items(cast, key = { "cast:" + it.id }, contentType = { "person" }) { PersonCard(it, it.characters.joinToString(", ")) }
    }
    val crew = remember(d.credits) {
        dev.protoflix.core.api.makerLines(d.credits).flatMap { l -> l.people.map { it to l.roles } }
            .map { (p, roles) -> p.copy(photoUrl = d.credits.firstOrNull { it.person_id == p.id }?.photo_url) to roles }
    }
    if (crew.isNotEmpty()) Shelf(stringResource(R.string.title_crew)) {
        items(crew, key = { "crew:" + it.first.id }, contentType = { "person" }) { (p, roles) ->
            PersonCard(p, roles.mapNotNull { roleWord(context, it) }.joinToString(", "))
        }
    }
    val saga = d.collection
    val family by rememberLoad("saga:${d.id}") {
        if (saga == null) emptyList() else api.items(collection = saga.id, limit = 24).items.filter { it.id != d.id }
    }
    val inSaga = (family as? Load.Ready)?.value.orEmpty()
    if (saga != null && inSaga.isNotEmpty()) Shelf(saga.name) {
        items(inSaga, key = { it.id }, contentType = { "poster" }) { item ->
            Box(Modifier.width(210.dp)) { PosterCard(item, "saga:${item.id}", onFocus = {}) { nav.push(Screen.Title(item.id)) } }
        }
        // The saga's own page: its titles in order, and those this server does not have.
        item(key = "saga-page", contentType = "saga-page") {
            Box(
                Modifier.width(210.dp).aspectRatio(2f / 3f).tvPress("saga-page:${saga.id}", radius = 14.dp) { nav.push(Screen.Saga(saga.id, saga.name)) }
                    .clip(Tok.RMd).background(Tok.Surface2).padding(20.dp),
                contentAlignment = Alignment.Center,
            ) { T(stringResource(R.string.saga_all), Type.Title, Tok.Text, maxLines = 3) }
        }
    }
    val genre = d.genres.firstOrNull()
    val alike by rememberLoad("alike:${d.id}") {
        if (genre == null) emptyList() else api.items(kind = d.kind, genre = genre, sort = "added_desc", limit = 16).items.filter { it.id != d.id }
    }
    val others = (alike as? Load.Ready)?.value.orEmpty().filter { o -> inSaga.none { it.id == o.id } }
    if (genre != null && others.isNotEmpty()) Shelf(stringResource(R.string.title_same_genre, genre)) {
        items(others, key = { it.id }, contentType = { "poster" }) { item ->
            Box(Modifier.width(210.dp)) { PosterCard(item, "alike:${item.id}", onFocus = {}) { nav.push(Screen.Title(item.id)) } }
        }
    }
    Spacer(Modifier.height(48.dp))
}

/** A shelf comes into view whole, its heading and the names under its cards with it, not only the card with the focus. */
@OptIn(ExperimentalFoundationApi::class)
/** A module's section of a title page; nothing at all while it has nothing to say or cannot answer. */
@Composable
private fun TitleSurface(s: SurfaceRef, itemId: String) {
    val context = remember(itemId) { SurfaceContext(itemId = itemId) }
    var params by remember { mutableStateOf(emptyMap<String, String>()) }
    val handle = rememberSurface(s.module, s.name, params, context)
    val actions = rememberSurfaceActions(s.module, s.name, context, handle)
    val scope = rememberSurfaceScope(handle, actions, params) { k, v -> params = params + (k to v) }
    val doc = (handle.state as? SurfaceState.Ready)?.doc ?: return
    if (doc.blocks.isEmpty()) return
    CompositionLocalProvider(LocalSurface provides scope) {
        Column(Modifier.padding(start = Tok.PageStart, top = 40.dp, end = 96.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            T(doc.title ?: s.label, Type.Title, maxLines = 1)
            ModuleOrigin(s.module)
            SurfaceColumn(doc.blocks, actions::handle)
        }
        SurfaceOverlays(actions)
    }
}

@Composable
private fun Shelf(title: String, content: LazyListScope.() -> Unit) {
    val whole = remember { BringIntoViewRequester() }
    val scope = rememberCoroutineScope()
    Column(
        Modifier
            .bringIntoViewRequester(whole)
            .onFocusChanged { if (it.hasFocus) scope.launch { whole.bringIntoView() } }
            .padding(top = 40.dp),
    ) {
        T(title, Type.Title, maxLines = 1, modifier = Modifier.padding(start = Tok.PageStart))
        LazyRow(
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 18.dp, bottom = 18.dp),
            horizontalArrangement = Arrangement.spacedBy(24.dp),
            content = content,
        )
    }
}

/** The label of a line of makers, for the roles its people share: « Réalisation et scénario ». */
private fun makerLabel(context: android.content.Context, roles: List<String>): String {
    val words = roles.mapNotNull {
        when (it) {
            "creator" -> context.getString(R.string.maker_creator)
            "director" -> context.getString(R.string.maker_director)
            "writer" -> context.getString(R.string.maker_writer)
            else -> null
        }
    }
    val line = if (words.size > 1) context.getString(R.string.maker_and, words.dropLast(1).joinToString(", "), words.last()) else words.firstOrNull().orEmpty()
    return line.replaceFirstChar { it.titlecase() }
}

@Composable
private fun PersonCard(p: dev.protoflix.core.api.Named, under: String) {
    val nav = LocalNav.current
    val id = p.id
    Column(Modifier.width(170.dp).liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier
                .tvPress("person:$id", radius = 14.dp) { nav.push(Screen.Person(id, p.name)) }
                .size(170.dp, 226.dp)
                .clip(Tok.RMd)
                .background(Tok.Surface2),
            contentAlignment = Alignment.Center,
        ) {
            if (p.photoUrl != null) Artwork(p.photoUrl, id, ArtWidth.Small, Modifier.fillMaxSize())
            else T(p.name.split(" ").mapNotNull { it.firstOrNull()?.toString() }.take(2).joinToString(""), Type.H2, Tok.TextMuted)
        }
        T(p.name, Type.Label, maxLines = 1)
        under.takeIf { it.isNotBlank() }?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
    }
}

@Composable
private fun TrackLine(audio: List<Track>?, subs: List<Track>?) {
    val context = LocalContext.current
    fun names(list: List<Track>?) = list.orEmpty().mapNotNull { languageName(it.language, context) }.distinct().take(4).joinToString(", ")
    val a = names(audio); val s = names(subs)
    if (a.isEmpty() && s.isEmpty()) return
    val parts = listOfNotNull(
        a.takeIf { it.isNotEmpty() }?.let { stringResource(R.string.title_audio, it) },
        s.takeIf { it.isNotEmpty() }?.let { stringResource(R.string.title_subtitles, it) },
    )
    T(parts.joinToString("    "), Type.Small, Tok.TextSecondary, maxLines = 1)
}
