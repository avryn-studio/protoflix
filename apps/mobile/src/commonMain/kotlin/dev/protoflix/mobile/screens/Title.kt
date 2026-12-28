package dev.protoflix.mobile.screens

import dev.protoflix.mobile.ui.shownTitle
import dev.protoflix.core.api.SessionRequest
import dev.protoflix.mobile.LocalPlatform
import kotlinx.coroutines.delay
import androidx.compose.runtime.LaunchedEffect
import dev.protoflix.mobile.ui.rememberArrival
import dev.protoflix.mobile.ui.playable
import dev.protoflix.mobile.ui.arrivingOf
import dev.protoflix.mobile.ui.ArrivalOverlay
import dev.protoflix.mobile.ui.ArrivalLine
import dev.protoflix.mobile.ui.ARRIVAL_REFRESH_MS
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import dev.protoflix.core.api.Credit
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.offline.KeptTitle
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.mobile.surfaces.LocalSurfaceOverlays
import dev.protoflix.mobile.surfaces.SurfaceContext
import dev.protoflix.mobile.surfaces.SurfaceOverlayHost
import dev.protoflix.mobile.surfaces.SurfaceSection
import dev.protoflix.mobile.surfaces.surfaceIcon
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.links_also_here
import dev.protoflix.mobile.res.links_also_shared
import dev.protoflix.mobile.res.links_offline_help
import dev.protoflix.mobile.res.links_shared_by
import dev.protoflix.mobile.res.title_cast
import dev.protoflix.mobile.res.role_creator
import dev.protoflix.mobile.res.role_director
import dev.protoflix.mobile.res.role_writer
import dev.protoflix.mobile.res.title_episode
import dev.protoflix.mobile.res.title_play
import dev.protoflix.mobile.res.title_play_episode
import dev.protoflix.mobile.res.title_resume
import dev.protoflix.mobile.res.title_resume_episode
import dev.protoflix.mobile.res.title_unavailable
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource
import org.jetbrains.compose.resources.pluralStringResource
import dev.protoflix.mobile.res.credits_saga
import dev.protoflix.mobile.res.credits_works
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.graphicsLayer
import dev.protoflix.mobile.ui.rememberTone
import dev.protoflix.mobile.ui.rememberLogoDark
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.res.title_restart
import dev.protoflix.mobile.res.title_on_tv
import dev.protoflix.mobile.res.title_my_list
import dev.protoflix.mobile.res.title_kept
import dev.protoflix.mobile.res.title_keep
import dev.protoflix.mobile.res.title_keep_pct
import dev.protoflix.mobile.res.title_keep_preparing
import dev.protoflix.mobile.res.title_keep_waiting
import dev.protoflix.mobile.res.home_left
import dev.protoflix.mobile.remote.RemoteIcons
import dev.protoflix.mobile.remote.Cast
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.offline.Kept
import dev.protoflix.mobile.res.keep_season
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.BoxWithConstraints

/** A film or a series: its picture, what it is, and for a series its seasons and episodes. */
@Composable
fun TitleScreen(id: String) {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val load = rememberLoad("title:$id") { api.detail(id) }
    val keep = rememberKeep()
    val pageScope = rememberCoroutineScope()
    val overlays = remember(id) { SurfaceOverlayHost(pageScope) }
    CompositionLocalProvider(LocalKeep provides keep, LocalSurfaceOverlays provides overlays) {
        Box(Modifier.fillMaxSize()) {
            when (val state = load.state) {
                Load.Loading -> CenteredSpinner()
                is Load.Failed -> Failure(state.error, load.retry, Modifier.align(Alignment.Center))
                is Load.Ready -> {
                    // While it downloads (ADR 0048), its percentage and the moment it has arrived come in by themselves.
                    var fresh by remember(id) { mutableStateOf<Detail?>(null) }
                    val shown = fresh ?: state.value
                    val arriving = shown.availability == "arriving" || shown.version?.availability == "arriving"
                    LaunchedEffect(id, arriving) {
                        while (arriving) {
                            delay(ARRIVAL_REFRESH_MS)
                            runCatching { api.detail(id) }.getOrNull()?.let { fresh = it }
                        }
                    }
                    // The server's forecast, once per opening, with what a play would send: a plan through its graphics
                    // card wakes the card now, so a play started a few seconds later begins without waiting on it.
                    val platform = LocalPlatform.current
                    LaunchedEffect(id) {
                        runCatching {
                            api.planPreview(SessionRequest(item_id = id, version_id = state.value.version?.id, capabilities = platform.capabilities(emptySet())))
                        }
                    }
                    TitleBody(shown)
                }
            }
            IconButton(
                Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
                Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Start)).padding(Tok.Sp2),
                ground = Tok.Bg.copy(alpha = 0.55f),
            )
            keep.Host(Modifier.align(Alignment.BottomCenter))
            overlays.Host(Modifier.align(Alignment.BottomCenter))
        }
    }
}

/**
 * Upright, the poster's way: the picture on top, the title's mark centred under it, one action that matters and the
 * others in a row of round buttons. Lying down, the cinema's: the picture fills the screen and what it is sits on its
 * left, as on the TV.
 */
@Composable
private fun TitleBody(d: Detail) {
    BoxWithConstraints(Modifier.fillMaxSize()) {
        if (maxWidth > maxHeight && maxWidth >= 560.dp) WideTitle(d, maxHeight) else TallTitle(d)
    }
}

@Composable
private fun TallTitle(d: Detail) {
    val base = LocalSession.current.server.orEmpty()
    val list = rememberLazyListState()
    // The page takes the title's colour, as the home's room does: under the picture, it falls to the dark ground.
    val tone by rememberTone(artUrl(base, d.backdrop?.url, ArtWidth.Small), d.id)
    LazyColumn(
        Modifier.fillMaxSize().drawBehind {
            // Solid under the picture (whose own gradient ends on this colour), then falling to the ground below it.
            val head = size.width * 1.15f
            val end = head + 260.dp.toPx()
            drawRect(Brush.verticalGradient(0f to tone, head / end to tone, 1f to Tok.Bg, startY = 0f, endY = end))
        },
        list, contentPadding = PaddingValues(bottom = Tok.Sp10),
    ) {
        item(key = "head") {
            // The picture moves at half the page's speed and fades as it leaves: depth, without a gimmick.
            val drift = if (list.firstVisibleItemIndex == 0) list.firstVisibleItemScrollOffset.toFloat() else 0f
            Box(Modifier.fillMaxWidth().aspectRatio(4f / 4.6f).clipToBounds()) {
                Art(
                    artUrl(base, d.backdrop?.url, ArtWidth.Large),
                    Modifier.fillMaxSize().graphicsLayer { translationY = drift * 0.5f; alpha = 1f - (drift / size.height).coerceIn(0f, 1f) * 0.6f },
                    hueOf(d.kind), key = d.id,
                )
                Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Tok.Bg.copy(alpha = 0.4f), 0.22f to Color.Transparent, 0.5f to Color.Transparent, 0.86f to tone.copy(alpha = 0.92f), 1f to tone)))
                Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = Tok.Gutter), horizontalAlignment = Alignment.CenterHorizontally) {
                    Headline(d, center = true)
                }
            }
        }
        item(key = "facts") {
            Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter), horizontalAlignment = Alignment.CenterHorizontally) {
                Spacer(Modifier.height(Tok.Sp3))
                Meta(d, center = true)
                Spacer(Modifier.height(Tok.Sp5))
                Actions(d, wide = false)
                d.synopsis?.takeIf { it.isNotBlank() }?.let { Synopsis(it, lines = 4) }
            }
        }
        rest(d, wide = false)
    }
}

@Composable
private fun WideTitle(d: Detail, height: androidx.compose.ui.unit.Dp) {
    val base = LocalSession.current.server.orEmpty()
    val list = rememberLazyListState()
    val tone by rememberTone(artUrl(base, d.backdrop?.url, ArtWidth.Small), d.id)
    val sides = WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)
    LazyColumn(Modifier.fillMaxSize().background(Tok.Bg), list, contentPadding = PaddingValues(bottom = Tok.Sp10)) {
        item(key = "head") {
            val drift = if (list.firstVisibleItemIndex == 0) list.firstVisibleItemScrollOffset.toFloat() else 0f
            Box(Modifier.fillMaxWidth().height(height).clipToBounds()) {
                Art(
                    artUrl(base, d.backdrop?.url, ArtWidth.Large),
                    Modifier.fillMaxSize().graphicsLayer { translationY = drift * 0.5f },
                    hueOf(d.kind), key = d.id,
                )
                // The title's colour from the left, where the words are; the dark ground below, where the page goes on.
                Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(0f to tone.copy(alpha = 0.97f), 0.34f to tone.copy(alpha = 0.82f), 0.62f to tone.copy(alpha = 0.2f), 0.8f to Color.Transparent)))
                Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Tok.Bg.copy(alpha = 0.45f), 0.2f to Color.Transparent, 0.7f to Color.Transparent, 1f to Tok.Bg)))
                Column(
                    Modifier.align(Alignment.BottomStart).fillMaxWidth(0.52f).windowInsetsPadding(sides)
                        .padding(start = Tok.Sp8, end = Tok.Sp4, bottom = Tok.Sp6),
                ) {
                    Headline(d, center = false)
                    Spacer(Modifier.height(Tok.Sp3))
                    Meta(d, center = false)
                    Spacer(Modifier.height(Tok.Sp5))
                    Actions(d, wide = true)
                    d.synopsis?.takeIf { it.isNotBlank() }?.let { Synopsis(it, lines = 3) }
                }
            }
        }
        rest(d, wide = true)
    }
}

/** What follows the head, the same either way: seasons and episodes, the modules' sections, the cast. */
private fun androidx.compose.foundation.lazy.LazyListScope.rest(d: Detail, wide: Boolean) {
    val pad: @Composable (@Composable () -> Unit) -> Unit = { content ->
        Box(if (wide) Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)).padding(horizontal = Tok.Sp4) else Modifier) { content() }
    }
    if (d.kind == "series") item(key = "seasons") { pad { Seasons(d.id, d.title) } }
    item(key = "sections") {
        val sections = LocalSession.current.screens.at(Placement.TITLE)
        val context = remember(d.id) { SurfaceContext(d.id) }
        val overlays = LocalSurfaceOverlays.current
        pad { Column { sections.forEach { s -> overlays?.let { SurfaceSection(s, context, it) } } } }
    }
    if (d.credits.isNotEmpty()) item(key = "cast") { pad { Cast(d.credits) } }
    d.collection?.let { saga -> item(key = "saga") { pad { SagaCard(saga) } } }
}

/** The title's drawn name (white when too dark for the room) or its words. */
@Composable
private fun Headline(d: Detail, center: Boolean) {
    val base = LocalSession.current.server.orEmpty()
    val logo = artUrl(base, d.logo?.url, ArtWidth.Small)
    if (logo != null) {
        val dark = rememberLogoDark(logo)
        AsyncImage(
            logo, d.title, Modifier.fillMaxWidth(if (center) 0.72f else 0.8f).height(if (center) 96.dp else 104.dp),
            alignment = if (center) Alignment.BottomCenter else Alignment.BottomStart,
            colorFilter = if (dark) androidx.compose.ui.graphics.ColorFilter.tint(Color.White, androidx.compose.ui.graphics.BlendMode.SrcIn) else null,
        )
    } else {
        T(d.title, Type.Hero, maxLines = 3, align = if (center) androidx.compose.ui.text.style.TextAlign.Center else null)
    }
}

/** Year, length, rating; the genres; the technical marks. */
@Composable
private fun Meta(d: Detail, center: Boolean) {
    val align = if (center) androidx.compose.ui.text.style.TextAlign.Center else null
    val length = d.duration_ms?.takeIf { it > 0 }?.let { duration(it) }
    val meta = listOfNotNull(d.year?.toString(), length, d.age_rating).joinToString(" · ")
    if (meta.isNotEmpty()) T(meta, Type.Body.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Medium), Color.White.copy(alpha = 0.9f), align = align)
    if (d.genres.isNotEmpty()) T(d.genres.joinToString(" · "), Type.Small, Color.White.copy(alpha = 0.66f), align = align, maxLines = 2)
    // Shared by another ProtoFlix (ADR 0050): whose; and where else the same work is.
    d.origin?.peer_name?.takeIf { it.isNotBlank() }?.let {
        T(stringResource(if (d.origin?.offline == true) Res.string.links_offline_help else Res.string.links_shared_by, it), Type.Small, Color.White.copy(alpha = 0.8f), align = align, maxLines = 2)
    }
    if (d.also.isNotEmpty()) {
        val nav = LocalNav.current
        FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3, if (center) Alignment.CenterHorizontally else Alignment.Start)) {
            d.also.forEach { a ->
                val label = a.origin?.peer_name?.let { stringResource(Res.string.links_also_shared, it) } ?: stringResource(Res.string.links_also_here)
                T(
                    label, Type.Small.copy(textDecoration = androidx.compose.ui.text.style.TextDecoration.Underline), Color.White.copy(alpha = 0.8f),
                    Modifier.press(label) { nav.open(Route.Title(a.id)) }, maxLines = 1,
                )
            }
        }
    }
    if (d.badges.isNotEmpty()) {
        Spacer(Modifier.height(Tok.Sp3))
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, if (center) Alignment.CenterHorizontally else Alignment.Start),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) { dev.protoflix.core.badgeLabels(d.badges).forEach { Badge(it) } }
    }
}

/**
 * The one action that matters, wide and white, with where the viewer stopped; then the others as round buttons in a
 * row (the list, the download, from the start, to a TV), instead of a stack of pills.
 */
@Composable
private fun Actions(d: Detail, wide: Boolean) {
    val nav = LocalNav.current
    val session = LocalSession.current
    // Arriving plays too (ADR 0048): what has arrived plays, the rest follows; a copy waits for the whole file.
    val available = playable(d.availability)
    val arrival = arrivingOf(d.version?.availability ?: d.availability, d.version?.arrival ?: d.arrival) ?: arrivingOf(d.availability, d.arrival)
    val p = d.progress
    val total = d.duration_ms
    val film = d.kind != "series"
    val resuming = film && p != null && !p.completed && p.position_ms > 0
    val primary: @Composable (Modifier) -> Unit = { m ->
        Column(m) {
            if (arrival != null) {
                ArrivalLine(arrival)
                Spacer(Modifier.height(Tok.Sp4))
            }
            if (!film) SeriesPlay(d.id)
            if (film) {
                Button(
                    stringResource(if (resuming) Res.string.title_resume else Res.string.title_play),
                    { nav.open(Route.Player(d.id, null, fromStart = false)) }, Modifier.fillMaxWidth(),
                    kind = ButtonKind.Contrast, icon = Icons.Play, enabled = available,
                )
                if (resuming && p != null && total != null && total > 0) {
                    Spacer(Modifier.height(Tok.Sp3))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.weight(1f).height(3.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.22f))) {
                            Box(Modifier.fillMaxWidth((p.position_ms.toFloat() / total).coerceIn(0f, 1f)).height(3.dp).background(Color.White, Tok.RPill))
                        }
                        Spacer(Modifier.width(Tok.Sp3))
                        T(stringResource(Res.string.home_left, duration(total - p.position_ms)), Type.Caption, Tok.TextSecondary, maxLines = 1)
                    }
                }
                if (!available) {
                    Spacer(Modifier.height(Tok.Sp2))
                    T(stringResource(Res.string.title_unavailable), Type.Caption, Tok.TextDim)
                }
            }
        }
    }
    val row: @Composable () -> Unit = {
        ListAction(d.id)
        if (resuming) Action(Icons.RotateCcw, stringResource(Res.string.title_restart), { nav.open(Route.Player(d.id, null, fromStart = true)) }, enabled = available)
        CopyFromLinkAction(d) // shared by another ProtoFlix, and allowed: onto this server
        if (film && session.account?.mayKeep == true) KeepAction(KeptTitle(d.id, d.title, d.kind, image = d.backdrop?.url, durationMs = d.duration_ms ?: 0, originalBytes = d.version?.technical?.size_bytes ?: 0), available && arrival == null)
        // On a TV (ADR 0044), from the resume point of the account signed in there; a series' is beside its episode.
        if (film && available) {
            Action(RemoteIcons.Cast, stringResource(Res.string.title_on_tv), { Cast.pick(RemoteCommand.play(d.id)) })
        }
    }
    if (wide) {
        Row(verticalAlignment = Alignment.Top) {
            if (film) {
                primary(Modifier.width(260.dp))
                Spacer(Modifier.width(Tok.Sp5))
            }
            Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp1)) { row() }
        }
    } else {
        primary(Modifier.fillMaxWidth())
        Spacer(Modifier.height(Tok.Sp5))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) { row() }
    }
    // Modules' buttons for this title: each opens its page, about this title.
    val buttons = session.screens.at(Placement.TITLE_ACTION)
    if (buttons.isNotEmpty()) {
        Spacer(Modifier.height(Tok.Sp4))
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, if (wide) Alignment.Start else Alignment.CenterHorizontally),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) {
            buttons.forEach { s -> Button(s.label, { nav.open(Route.Surface(s.module, s.name, s.label, emptyMap(), d.id)) }, icon = surfaceIcon(s)) }
        }
    }
}

/** A round button and its word under it. */
@Composable
internal fun Action(icon: ImageVector, label: String, onClick: () -> Unit, enabled: Boolean = true, busy: Boolean = false, on: Boolean = false) {
    Column(
        // Busy still answers: the copy on its way offers to stop it (tried on the Pixel 9 Pro: the touch did nothing).
        Modifier.widthIn(min = 76.dp).press(label) { if (enabled) onClick() }
            .graphicsLayer { alpha = if (enabled) 1f else 0.4f }.padding(vertical = Tok.Sp1),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        val ground by androidx.compose.animation.animateColorAsState(Color.White.copy(alpha = if (on) 0.24f else 0.11f), label = "action")
        Box(Modifier.size(50.dp).background(ground, Tok.RPill), contentAlignment = Alignment.Center) {
            if (busy) Spinner(Modifier.size(20.dp), Tok.Text) else Icon(icon, size = 22.dp)
        }
        Spacer(Modifier.height(6.dp))
        T(label, Type.Caption.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Medium), Tok.TextSecondary, maxLines = 1)
    }
}

/**
 * A series: the episode to play, as the web chooses it: the first one not seen to its end, season after season (a
 * started one included). Without it, a series page had nothing to press but its episodes, further down.
 */
@Composable
private fun SeriesPlay(seriesId: String) {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val next = rememberLoad("next-up:$seriesId") {
        var found: Pair<Item, Item>? = null
        for (season in api.children(seriesId).items) {
            val e = api.children(season.id).items.firstOrNull { it.progress?.completed != true && playable(it.availability) }
            if (e != null) {
                found = season to e
                break
            }
        }
        found
    }
    val (season, e) = (next.state as? Load.Ready)?.value ?: return
    val started = (e.progress?.position_ms ?: 0) > 0
    Button(
        stringResource(if (started) Res.string.title_resume_episode else Res.string.title_play_episode, season.index_number ?: 1, e.index_number ?: 1),
        { nav.open(Route.Player(e.id, seriesId, fromStart = false)) }, Modifier.fillMaxWidth(),
        kind = ButtonKind.Contrast, icon = Icons.Play,
    )
    Spacer(Modifier.height(Tok.Sp3))
    dev.protoflix.mobile.remote.CastButton({ RemoteCommand.play(e.id, seriesId).copy(up_next = true) }, Modifier.fillMaxWidth())
}

/** "Télécharger", round: where the copy stands, and a touch on one asked offers to remove it. */
@Composable
private fun KeepAction(t: KeptTitle, enabled: Boolean) {
    val keep = LocalKeep.current ?: return
    val k = keptOf(t.itemId)
    when {
        k == null || k.state == Kept.FAILED -> Action(Icons.Download, stringResource(Res.string.title_keep), { keep.choose(t) }, enabled = enabled)
        k.state == Kept.KEPT -> Action(Icons.Check, stringResource(Res.string.title_kept), { keep.confirmRemove(k) }, on = true)
        // On its way: how far, in the few words the round's label holds.
        else -> Action(
            Icons.Download,
            when {
                k.state == Kept.FETCHING && k.done > 0 && k.sizeBytes > 0 ->
                    stringResource(Res.string.title_keep_pct, (k.done * 100 / k.sizeBytes).toInt().coerceIn(0, 99))
                k.state == Kept.FETCHING -> stringResource(Res.string.title_keep_waiting)
                else -> stringResource(Res.string.title_keep_preparing)
            },
            { keep.confirmRemove(k) }, busy = true,
        )
    }
}

/** A technical mark: 4K in the house's gold (DESIGN.md), the others as quiet outlined tags. */
@Composable
private fun Badge(text: String) {
    val gold = text == dev.protoflix.core.BADGE_4K
    T(
        text, Type.Tiny, if (gold) Tok.Bg else Color.White.copy(alpha = 0.85f),
        Modifier
            .clip(Tok.RSm)
            .then(if (gold) Modifier.background(Tok.Gold) else Modifier.border(1.dp, Color.White.copy(alpha = 0.3f), Tok.RSm))
            .padding(horizontal = 7.dp, vertical = 3.dp),
        maxLines = 1,
    )
}

/** A few lines, and the rest on a touch. */
@Composable
private fun Synopsis(text: String, lines: Int) {
    var open by rememberSaveable { mutableStateOf(false) }
    Spacer(Modifier.height(Tok.Sp5))
    T(
        text, Type.Body, Tok.TextSecondary,
        Modifier.fillMaxWidth().animateContentSize().clickable(role = Role.Button) { open = !open },
        maxLines = if (open) Int.MAX_VALUE else lines,
    )
}

@Composable
private fun Seasons(seriesId: String, seriesTitle: String) {
    val api = LocalSession.current.api ?: return
    val seasons = rememberLoad("children:$seriesId") { api.children(seriesId).items }
    val list = (seasons.state as? Load.Ready)?.value ?: run {
        Box(Modifier.fillMaxWidth().padding(Tok.Sp6), contentAlignment = Alignment.Center) {
            when (val s = seasons.state) {
                is Load.Failed -> Failure(s.error, seasons.retry)
                else -> Spinner()
            }
        }
        return
    }
    if (list.isEmpty()) return
    var chosen by rememberSaveable(seriesId) { mutableStateOf(list.firstOrNull { it.progress?.let { p -> !p.completed } == true }?.id ?: list.first().id) }
    Column(Modifier.padding(top = Tok.Sp6)) {
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            items(list, key = { it.id }) { s ->
                val on = s.id == chosen
                T(
                    s.title, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                    Modifier
                        .clip(Tok.RPill)
                        .background(if (on) Tok.Text else Tok.Surface2)
                        .clickable(role = Role.Tab) { chosen = s.id }
                        .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                    maxLines = 1,
                )
            }
        }
        Episodes(chosen, seriesId, seriesTitle, list.firstOrNull { it.id == chosen }?.title.orEmpty())
    }
}

@Composable
private fun Episodes(seasonId: String, seriesId: String, seriesTitle: String, seasonTitle: String) {
    val api = LocalSession.current.api ?: return
    val load = rememberLoad("children:$seasonId") { api.children(seasonId).items }
    when (val state = load.state) {
        Load.Loading -> Box(Modifier.fillMaxWidth().padding(Tok.Sp6), contentAlignment = Alignment.Center) { Spinner() }
        is Load.Failed -> Failure(state.error, load.retry)
        is Load.Ready -> Column(Modifier.padding(top = Tok.Sp3)) {
            KeepSeason(state.value, seriesId, seriesTitle, seasonTitle)
            state.value.forEach { Episode(it, seriesId, seriesTitle, seasonTitle) }
        }
    }
}

@Composable
private fun Episode(e: Item, seriesId: String, seriesTitle: String, seasonTitle: String) {
    val base = LocalSession.current.server.orEmpty()
    val nav = LocalNav.current
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(enabled = playable(e.availability), role = Role.Button, onClickLabel = e.title) {
                nav.open(Route.Player(e.id, seriesId, fromStart = false))
            }
            .padding(start = Tok.Gutter, end = Tok.Sp2, top = Tok.Sp2, bottom = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(132.dp).aspectRatio(16f / 9f).clip(Tok.RSm)) {
            Art(artUrl(base, e.backdrop?.url, ArtWidth.Small), Modifier.fillMaxSize(), hueOf(e.kind), key = e.id)
            rememberArrival(e.id, e.availability, e.arrival)?.let { ArrivalOverlay(it.percent, 36.dp, label = false) }
            val p = e.progress
            val total = e.duration_ms
            if (p != null && total != null && total > 0) {
                ProgressLine(if (p.completed) 1f else p.position_ms.toFloat() / total, Modifier.align(Alignment.BottomStart))
            }
        }
        Spacer(Modifier.width(Tok.Sp3))
        val line = stringResource(Res.string.title_episode, e.index_number ?: 0, e.shownTitle())
        Column(Modifier.weight(1f)) {
            T(line, Type.Label, maxLines = 2)
            e.duration_ms?.takeIf { it > 0 }?.let { T(duration(it), Type.Caption, Tok.TextMuted) }
        }
        if (LocalSession.current.account?.mayKeep == true) {
            KeepIcon(episodeKept(e, seriesId, seriesTitle, seasonTitle, line), e.availability == "available")
        }
    }
}

private fun episodeKept(e: Item, seriesId: String, seriesTitle: String, seasonTitle: String, line: String) =
    KeptTitle(e.id, e.title, e.kind, seriesId, seriesTitle, listOf(seasonTitle, line).filter { it.isNotEmpty() }.joinToString(" · "), e.backdrop?.url, e.duration_ms ?: 0)

/** « Download the season »: the episodes not yet on the device, one choice of quality for all. */
@Composable
private fun KeepSeason(episodes: List<Item>, seriesId: String, seriesTitle: String, seasonTitle: String) {
    if (LocalSession.current.account?.mayKeep != true) return
    val keep = LocalKeep.current ?: return
    val missing = episodes.filter { it.availability == "available" && keptOf(it.id).let { k -> k == null || k.state == Kept.FAILED } }
        .map { it to stringResource(Res.string.title_episode, it.index_number ?: 0, it.shownTitle()) }
    if (missing.size < 2) return
    Button(
        stringResource(Res.string.keep_season), { keep.chooseAll(missing.map { (e, line) -> episodeKept(e, seriesId, seriesTitle, seasonTitle, line) }) },
        Modifier.padding(horizontal = Tok.Gutter).padding(bottom = Tok.Sp2), kind = ButtonKind.Ghost, icon = Icons.Download,
    )
}

@Composable
private fun Cast(credits: List<Credit>) {
    val base = LocalSession.current.server.orEmpty()
    val nav = LocalNav.current
    val words = mapOf(
        "director" to stringResource(Res.string.role_director),
        "writer" to stringResource(Res.string.role_writer),
        "creator" to stringResource(Res.string.role_creator),
    )
    // The actors once each, every character with them; then the makers once each, under their roles (as on the web).
    val faces = remember(credits, words) {
        dev.protoflix.core.api.actorsOf(credits).map { it to it.characters.joinToString(", ") } +
            dev.protoflix.core.api.makerLines(credits).flatMap { l ->
                l.people.map { p -> p.copy(photoUrl = credits.firstOrNull { it.person_id == p.id }?.photo_url) to l.roles.mapNotNull { words[it] }.joinToString(", ") }
            }
    }
    if (faces.isEmpty()) return
    Column(Modifier.padding(top = Tok.Sp8)) {
        T(stringResource(Res.string.title_cast), Type.Large, modifier = Modifier.padding(horizontal = Tok.Gutter))
        Spacer(Modifier.height(Tok.Sp3))
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(faces.take(40), key = { (p, under) -> p.id + under }) { (p, under) ->
                // A face opens what the person is credited on here (as on the web and the TV).
                Column(Modifier.width(84.dp).press(p.name) { nav.open(Route.Person(p.id, p.name)) }, horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(Modifier.size(72.dp).clip(Tok.RPill).background(Tok.Surface2), contentAlignment = Alignment.Center) {
                        // No photo: the initials, as the person's page draws them.
                        if (p.photoUrl == null) T(initials(p.name), Type.Label, Tok.TextMuted)
                        else Art(artUrl(base, p.photoUrl, ArtWidth.Small), Modifier.fillMaxSize())
                    }
                    Spacer(Modifier.height(Tok.Sp2))
                    T(p.name, Type.Caption, Tok.TextSecondary, maxLines = 2)
                    if (under.isNotBlank()) T(under, Type.Caption, Tok.TextDim, maxLines = 1)
                }
            }
        }
    }
}

/** The saga the title belongs to: a wide card to all its titles. */
@Composable
private fun SagaCard(saga: dev.protoflix.core.api.CollectionRef) {
    val api = LocalSession.current.api ?: return
    val base = LocalSession.current.server.orEmpty()
    val nav = LocalNav.current
    val info = (rememberLoad("saga:${saga.id}") { api.collection(saga.id) }.state as? Load.Ready)?.value
    Box(
        Modifier.padding(top = Tok.Sp8, start = Tok.Gutter, end = Tok.Gutter).fillMaxWidth().aspectRatio(21f / 9f)
            .shadow(10.dp, Tok.RCard).clip(Tok.RCard).press(saga.name) { nav.open(Route.Saga(saga.id, saga.name)) },
    ) {
        Art(artUrl(base, info?.backdrop_url, ArtWidth.Medium), Modifier.fillMaxSize(), key = saga.id)
        Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(0f to Color.Black.copy(alpha = 0.78f), 0.75f to Color.Black.copy(alpha = 0.1f))))
        Row(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(Tok.Sp4), verticalAlignment = Alignment.Bottom) {
            Column(Modifier.weight(1f)) {
                T(stringResource(Res.string.credits_saga).uppercase(), Type.Caption, Color.White.copy(alpha = 0.72f))
                T(saga.name, Type.Section, Color.White, maxLines = 2)
                info?.item_count?.takeIf { it > 0 }?.let { T(pluralStringResource(Res.plurals.credits_works, it, it), Type.Caption, Color.White.copy(alpha = 0.72f)) }
            }
            Icon(Icons.ChevronRight, size = 22.dp, tint = Color.White)
        }
    }
}

/** "Ma liste", round: the title is in the account's list or not; a touch changes it, said at once, sent behind. */
@Composable
private fun ListAction(id: String) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    val list = rememberLoad("my-list") { api.myList().items.map { it.id }.toSet() }
    val known = (list.state as? Load.Ready)?.value?.contains(id) ?: return
    var mine by remember(id, known) { mutableStateOf(known) }
    var busy by remember { mutableStateOf(false) }
    Action(
        if (mine) Icons.Check else Icons.Plus,
        stringResource(Res.string.title_my_list),
        {
            val was = mine
            mine = !was
            busy = true
            scope.launch {
                val ok = runCatching { if (was) api.removeFromList(id) else api.addToList(id) }.isSuccess
                if (!ok) mine = was
                busy = false
                list.retry()
            }
        },
        enabled = !busy,
        on = mine,
    )
}
