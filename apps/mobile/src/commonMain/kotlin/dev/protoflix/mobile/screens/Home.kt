package dev.protoflix.mobile.screens

import dev.protoflix.mobile.ui.shownTitle
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.ResumeEntry
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.account_open
import dev.protoflix.mobile.res.episode_line
import dev.protoflix.mobile.res.home_empty
import dev.protoflix.mobile.res.home_left
import dev.protoflix.mobile.res.home_list
import dev.protoflix.mobile.res.home_recent_movies
import dev.protoflix.mobile.res.home_recent_series
import dev.protoflix.mobile.res.title_play
import dev.protoflix.mobile.res.title_resume
import dev.protoflix.mobile.surfaces.HomeSurface
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.extent
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.rememberTone
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource
import kotlin.math.abs
import kotlin.math.roundToInt
import dev.protoflix.mobile.ui.Avatar

private class HomeData(
    val featured: Item?,
    val resume: List<ResumeEntry>,
    val movies: List<Item>,
    val series: List<Item>,
    val list: List<Item>,
)

/**
 * The room takes the colour of what you were watching (surface brief, "La salle qui prend la couleur"): its top floods
 * with the title's colour, its name stands large, and what is in progress is a stack of cards thumbed through with a
 * finger, the room recolouring at each one. Then the rows of what is new.
 */
@Composable
fun HomeScreen(onAccount: () -> Unit) {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val load = rememberLoad("home") {
        coroutineScope {
            val movies = async { api.items(kind = "movie", sort = "added_desc", limit = 20).items }
            val series = async { api.items(kind = "series", sort = "added_desc", limit = 20).items }
            val resume = async { runCatching { api.resume() }.getOrDefault(emptyList()) }
            val list = async { runCatching { api.myList().items }.getOrDefault(emptyList()) }
            val m = movies.await()
            val s = series.await()
            HomeData((m.take(4) + s.take(3)).firstOrNull { it.backdrop != null } ?: m.firstOrNull() ?: s.firstOrNull(), resume.await(), m, s, list.await())
        }
    }
    val list = rememberLazyListState()
    val keep = rememberKeep()
    val kept = keptHere()
    CompositionLocalProvider(LocalKeep provides keep) {
        Box(Modifier.fillMaxSize()) {
            when (val state = load.state) {
                Load.Loading -> CenteredSpinner()
                // No network: what is kept on the device is all there is to watch.
                is Load.Failed -> if (state.error is Unreachable && kept.isNotEmpty()) {
                    KeptList(kept, Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(top = 56.dp))
                } else {
                    Failure(state.error, load.retry, Modifier.align(Alignment.Center))
                }
                is Load.Ready -> {
                    val d = state.value
                    LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(bottom = Tok.Sp10)) {
                        item(key = "room") { Room(d.resume, d.featured) }
                        if (kept.isNotEmpty()) item(key = "kept") { KeptShelf() }
                        session.screens.at(Placement.HOME).forEach { s -> item(key = "surface:${s.module}/${s.name}") { HomeSurface(s) } }
                        item(key = "movies") { PosterShelf(stringResource(Res.string.home_recent_movies), d.movies) }
                        item(key = "series") { PosterShelf(stringResource(Res.string.home_recent_series), d.series) }
                        item(key = "list") { PosterShelf(stringResource(Res.string.home_list), d.list) { nav.open(Route.MyList) } }
                        if (d.movies.isEmpty() && d.series.isEmpty()) item(key = "empty") {
                            T(stringResource(Res.string.home_empty), Type.Body, Tok.TextMuted, Modifier.padding(Tok.Gutter))
                        }
                    }
                }
            }
            // The brand and the account, over the room's colour; once the page moves, a dark ground fades in under them.
            val scrolled = list.firstVisibleItemIndex > 0 || list.firstVisibleItemScrollOffset > 120
            val veil by animateFloatAsState(if (scrolled) 1f else 0f, tween(Motion.Normal), label = "veil")
            Row(
                Modifier
                    .fillMaxWidth()
                    .background(Tok.Bg.copy(alpha = veil))
                    .windowInsetsPadding(WindowInsets.statusBars)
                    .padding(bottom = Tok.Sp2)
                    .padding(start = Tok.Gutter + 2.dp, end = Tok.Sp2, top = Tok.Sp1),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Brand(Modifier.weight(1f))
                dev.protoflix.mobile.remote.RemoteEntry()
                Box {
                    val account = session.account
                    val name = account?.display_name?.ifBlank { null } ?: account?.email.orEmpty()
                    Box(
                        Modifier.size(48.dp).clip(Tok.RPill).clickable(role = Role.Button, onClickLabel = stringResource(Res.string.account_open), onClick = onAccount)
                            .semantics { contentDescription = name },
                        contentAlignment = Alignment.Center,
                    ) { Avatar(name.ifEmpty { "?" }, account?.id ?: name, 36.dp, account?.color) }
                    if (session.updates.available != null) {
                        Box(Modifier.align(Alignment.TopEnd).padding(10.dp).size(8.dp).background(Tok.Accent, Tok.RPill))
                    }
                }
            }
            keep.Host(Modifier.align(Alignment.BottomCenter))
        }
    }
}

/** ProtoFlix: "Proto" in white, "Flix" in the brand's red, the play triangle before it. */
@Composable
fun Brand(modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        androidx.compose.foundation.Canvas(Modifier.size(13.dp, 15.dp)) {
            drawPath(androidx.compose.ui.graphics.Path().apply { moveTo(0f, 0f); lineTo(size.width, size.height / 2); lineTo(0f, size.height); close() }, Tok.Accent)
        }
        Spacer(Modifier.width(7.dp))
        T("Proto", Type.Large.copy(fontSize = 19.sp, fontWeight = androidx.compose.ui.text.font.FontWeight.Bold, letterSpacing = (-0.5).sp))
        T("Flix", Type.Large.copy(fontSize = 19.sp, fontWeight = androidx.compose.ui.text.font.FontWeight.Bold, letterSpacing = (-0.5).sp), Tok.Accent)
    }
}

/** One card of the stack: what is in progress, or the newest title when nothing is. */
private class Card(val item: Item, val title: String, val line: String?, val progress: Float?, val left: Long?, val open: Route, val play: Route)

@Composable
private fun Room(resume: List<ResumeEntry>, featured: Item?) {
    val episode = @Composable { e: ResumeEntry -> stringResource(Res.string.episode_line, e.season_number ?: 0, e.item.index_number ?: 0, e.item.shownTitle()) }
    val cards = resume.map { e ->
        val left = (e.duration_ms - e.position_ms).takeIf { e.duration_ms > 0 && it > 0 }
        Card(
            item = e.item,
            title = e.parent_title ?: e.item.title,
            line = if (e.item.kind == "episode") episode(e) else listOfNotNull(e.item.year?.toString(), e.item.genres.firstOrNull()).joinToString(" · ").ifEmpty { null },
            progress = if (e.duration_ms > 0) (e.position_ms.toFloat() / e.duration_ms).coerceIn(0f, 1f) else null,
            left = left,
            open = Route.Title(e.parent_id ?: e.item.id),
            play = Route.Player(e.item.id, e.parent_id, fromStart = false),
        )
    }.ifEmpty {
        featured?.let { f ->
            listOf(Card(f, f.title, listOfNotNull(f.year?.toString(), extent(f), f.genres.firstOrNull()).joinToString(" · ").ifEmpty { null },
                null, null, Route.Title(f.id),
                // A series is no film: its page knows which episode comes first (the server refuses to play it whole).
                if (f.kind == "series") Route.Title(f.id) else Route.Player(f.id, null, fromStart = false)))
        } ?: emptyList()
    }
    if (cards.isEmpty()) {
        Spacer(Modifier.windowInsetsPadding(WindowInsets.statusBars).height(72.dp))
        return
    }
    var front by remember(cards.size) { mutableIntStateOf(0) }
    val current = cards[front % cards.size]
    val base = LocalSession.current.server.orEmpty()
    val tone by rememberTone(artUrl(base, current.item.backdrop?.url ?: current.item.poster?.url, ArtWidth.Small), current.item.id)

    Box(
        Modifier
            .fillMaxWidth()
            .drawBehind {
                // The room: the title's colour at the top, lit a little at its heart, falling to the dark ground.
                drawRect(Brush.verticalGradient(0f to tone, 0.55f to tone.copy(alpha = 0.55f), 1f to Tok.Bg))
                drawRect(Brush.radialGradient(listOf(Color.White.copy(alpha = 0.10f), Color.Transparent), center = androidx.compose.ui.geometry.Offset(size.width * 0.8f, 0f), radius = size.width * 0.9f))
            },
    ) {
        Column(Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(top = 72.dp)) {
            AnimatedContent(
                current,
                transitionSpec = {
                    (fadeIn(tween(Motion.Enter, easing = Motion.Cine)) + slideInVertically(tween(Motion.Enter, easing = Motion.Cine)) { it / 3 }) togetherWith
                        (fadeOut(tween(Motion.Fast)) + slideOutVertically(tween(Motion.Normal)) { -it / 4 })
                },
                label = "room-title",
            ) { c ->
                Column(Modifier.padding(horizontal = Tok.Gutter + 2.dp)) {
                    T(c.title, Type.Hero, maxLines = 2)
                    val meta = c.line.orEmpty()
                    if (meta.isNotEmpty()) {
                        Spacer(Modifier.height(Tok.Sp2))
                        T(meta, Type.Body, Color.White.copy(alpha = 0.82f), maxLines = 1)
                    }
                }
            }
            Spacer(Modifier.height(Tok.Sp6))
            Stack(cards, front) { front = it }
            Spacer(Modifier.height(Tok.Sp4))
        }
    }
}

/**
 * The cards in progress, the front one whole and the next two showing above it. A finger throws the front card aside
 * (either way) and the next comes forward; a touch opens the title, the round button plays it where it stopped.
 */
@Composable
private fun Stack(cards: List<Card>, front: Int, onFront: (Int) -> Unit) {
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val drag = remember { Animatable(0f) }
    val density = LocalDensity.current
    val n = cards.size
    BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter)) {
        val width = with(density) { maxWidth.toPx() }
        val behind = minOf(2, n - 1)
        Box(Modifier.fillMaxWidth().padding(top = (behind * 22).dp)) {
            // Back to front: the farthest card first.
            for (depth in behind downTo 0) {
                val c = cards[(front + depth) % n]
                val moved = (abs(drag.value) / width).coerceIn(0f, 1f)
                // As the front card leaves, the ones behind come one step forward.
                val step = if (depth == 0) 0f else depth - moved
                val scale by animateFloatAsState(1f - step * 0.07f, spring(stiffness = 500f), label = "scale")
                val lift by animateFloatAsState(step * 22f, spring(stiffness = 500f), label = "lift")
                Box(
                    Modifier
                        .fillMaxWidth()
                        .aspectRatio(16f / 10f)
                        .offset { IntOffset(if (depth == 0) drag.value.roundToInt() else 0, -with(density) { lift.dp.toPx() }.roundToInt()) }
                        .graphicsLayer {
                            scaleX = scale
                            scaleY = scale
                            rotationZ = if (depth == 0) drag.value / width * 8f else 0f
                            alpha = if (depth == 0) 1f else (1f - step * 0.28f)
                        }
                        .shadow(if (depth == 0) 24.dp else 8.dp, Tok.RHero, ambientColor = Color.Black, spotColor = Color.Black)
                        .clip(Tok.RHero)
                        .then(
                            if (depth == 0 && n > 1) Modifier.pointerInput(front) {
                                detectHorizontalDragGestures(
                                    onDragEnd = {
                                        scope.launch {
                                            if (abs(drag.value) > width * 0.28f) {
                                                drag.animateTo(if (drag.value > 0) width * 1.3f else -width * 1.3f, tween(Motion.Normal, easing = Motion.In))
                                                onFront((front + 1) % n)
                                                drag.snapTo(0f)
                                            } else {
                                                drag.animateTo(0f, spring(dampingRatio = 0.7f, stiffness = 400f))
                                            }
                                        }
                                    },
                                    onDragCancel = { scope.launch { drag.animateTo(0f, spring()) } },
                                ) { change, amount ->
                                    change.consume()
                                    scope.launch { drag.snapTo(drag.value + amount) }
                                }
                            } else Modifier,
                        )
                        .clickable(enabled = depth == 0, role = Role.Button, onClickLabel = c.title) { nav.open(c.open) },
                ) {
                    if (depth == 0) StackCard(c, onPlay = { nav.open(c.play) })
                    else Art(artUrl(LocalSession.current.server.orEmpty(), c.item.backdrop?.url ?: c.item.poster?.url, ArtWidth.Medium), Modifier.fillMaxSize(), key = c.item.id)
                }
            }
        }
    }
    if (n > 1) {
        Row(Modifier.fillMaxWidth().padding(top = Tok.Sp3), horizontalArrangement = Arrangement.Center) {
            for (i in 0 until n.coerceAtMost(8)) {
                val on = i == front % n
                val w by animateFloatAsState(if (on) 18f else 6f, tween(Motion.Normal, easing = Motion.Cine), label = "dot")
                Box(Modifier.padding(horizontal = 3.dp).size(w.dp, 6.dp).background(Color.White.copy(alpha = if (on) 0.95f else 0.35f), Tok.RPill))
            }
        }
    }
}

@Composable
private fun StackCard(c: Card, onPlay: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    Box(Modifier.fillMaxSize()) {
        Art(artUrl(base, c.item.backdrop?.url ?: c.item.poster?.url, ArtWidth.Medium), Modifier.fillMaxSize(), key = c.item.id)
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.35f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.78f))))
        // Play where it stopped: the one white circle of the card.
        Box(
            Modifier
                .align(Alignment.TopEnd)
                .padding(Tok.Sp3)
                .size(56.dp)
                .shadow(10.dp, Tok.RPill)
                .background(Tok.Text, Tok.RPill)
                .clip(Tok.RPill)
                .clickable(role = Role.Button, onClickLabel = c.title, onClick = onPlay)
                .semantics { contentDescription = c.title },
            contentAlignment = Alignment.Center,
        ) { Icon(Icons.Play, size = 24.dp, tint = Tok.Bg) }
        Column(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(Tok.Sp4)) {
            T(stringResource(if (c.progress != null) Res.string.title_resume else Res.string.title_play), Type.Title.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold))
            c.left?.let { T(stringResource(Res.string.home_left, duration(it)), Type.Small, Color.White.copy(alpha = 0.8f)) }
            c.progress?.let { p ->
                Spacer(Modifier.height(Tok.Sp3))
                Box(Modifier.fillMaxWidth().height(4.dp).background(Color.White.copy(alpha = 0.28f), Tok.RPill)) {
                    Box(Modifier.fillMaxWidth(p).height(4.dp).background(Color.White, Tok.RPill))
                }
            }
        }
    }
}
