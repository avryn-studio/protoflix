package dev.protoflix.tv.ui.surfaces

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.surfaces.Block
import dev.protoflix.core.surfaces.LivePatch
import dev.protoflix.core.surfaces.MetaPair
import dev.protoflix.core.surfaces.RowAction
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceMedia
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.screens.Scene
import dev.protoflix.tv.ui.screens.SceneImage
import dev.protoflix.tv.ui.screens.Shade
import kotlinx.coroutines.delay

/*
 * The blocks of version 2 (ADR 0030, « Version 2 des blocs »): pages as rich as a hand-made one, drawn with the app's
 * own scenes, buttons and focus. Whatever moves (a progress, a rate) is patched by id from the server's live route,
 * without the page being drawn again.
 */

/** What the blocks of one surface share: its live patches, its parameters, its actions panel. */
class SurfaceScope(
    val patches: SnapshotStateMap<String, LivePatch>,
    val params: Map<String, String>,
    val setParam: (String, String) -> Unit,
    val openMenu: (String, List<RowAction>, SurfaceAction?) -> Unit,
)

val LocalSurface = staticCompositionLocalOf<SurfaceScope?> { null }

/** The closed palette of the contract, in this app's own tints. */
fun accentColor(accent: String?): Color? = when (accent) {
    "blue" -> Tok.Info
    "teal" -> Tok.HueTv
    "green" -> Tok.Success
    "amber" -> Tok.Gold
    "orange" -> Tok.Warning
    "red" -> Tok.Accent
    "pink" -> Color(0xFFFF6FB5)
    "violet" -> Color(0xFF9D7CFF)
    "gray" -> Tok.TextMuted
    else -> null
}

/** OK on something with several actions opens them in a panel; with one way only, it takes it. */
fun runOrMenu(scope: SurfaceScope?, title: String, actions: List<RowAction>, action: SurfaceAction?, onAction: OnSurfaceAction) {
    when {
        actions.isNotEmpty() && scope != null -> scope.openMenu(title, actions, action)
        action != null -> onAction(action, emptyMap())
        actions.size == 1 -> onAction(actions[0].action, emptyMap())
    }
}

@Composable
fun HeaderView(h: Block.Header, onAction: OnSurfaceAction) {
    val fx = LocalEffects.current
    val accent = accentColor(h.accent) ?: Tok.ToneNeutral
    val scope = LocalSurface.current
    Box(Modifier.fillMaxWidth().height(if (h.art != null) 360.dp else 260.dp).clip(Tok.RLg)) {
        val artUrl = h.art?.url
        if (artUrl != null) {
            Scene(SceneImage(h.title, artUrl), accent.copy(alpha = 1f), Shade(leftStop = 0.7f, bottom = 0.6f), Modifier.fillMaxSize(), settleMs = 0)
        } else {
            Box(Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Brush.horizontalGradient(0f to accent.copy(alpha = if (fx.ambient) 0.45f else 0.25f), 1f to Tok.Bg)))
        }
        Column(Modifier.align(Alignment.BottomStart).padding(32.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                h.icon?.let { Icon(surfaceIcon(it), 40.dp, Tok.Text) }
                T(h.title, Type.H1, maxLines = 1)
            }
            h.subtitle?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 2) }
            if (h.stats.isNotEmpty()) Row(horizontalArrangement = Arrangement.spacedBy(44.dp)) {
                h.stats.take(6).forEach { s ->
                    val v = s.id?.let { scope?.patches?.get(it)?.value } ?: s.value
                    Column {
                        T(v, Type.H2.copy(color = if (s.tone == "neutral") Tok.Text else toneColor(s.tone)), maxLines = 1)
                        T(s.label, Type.Small, Tok.TextSecondary, maxLines = 1)
                    }
                }
            }
            if (h.actions.isNotEmpty()) Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                h.actions.take(4).forEachIndexed { i, a ->
                    Button(a.label, icon = a.icon?.let { surfaceIcon(it) }, kind = if (i == 0) ButtonKind.Primary else ButtonKind.Secondary) { onAction(a.action, emptyMap()) }
                }
            }
        }
    }
}

@Composable
fun FeatureView(f: Block.Feature, onAction: OnSurfaceAction) {
    val patch = LocalSurface.current?.patches?.get(f.id)
    Row(
        Modifier.fillMaxWidth().clip(Tok.RLg).background(Tok.Surface2).padding(24.dp),
        horizontalArrangement = Arrangement.spacedBy(28.dp),
    ) {
        MediaView(f.media ?: f.art?.let { SurfaceMedia(it, "backdrop") }, f.id, big = true)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                T(f.title, Type.H2, maxLines = 2, modifier = Modifier.weight(1f, fill = false))
                (patch?.badge ?: f.badge)?.let { Badge(it, patch?.tone ?: f.tone) }
            }
            (patch?.detail ?: f.subtitle)?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 2) }
            f.text?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 3) }
            MetaLine(f.meta)
            (patch?.progress ?: f.progress)?.let { p -> ProgressWithLabel(p, patch?.progress_label ?: f.progressLabel, patch?.tone ?: f.tone) }
            val buttons = f.actions.take(4)
            if (buttons.isNotEmpty() || f.action != null) Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                f.action?.let { a -> Button(stringResource(R.string.action_open), kind = ButtonKind.Primary) { onAction(a, emptyMap()) } }
                buttons.forEachIndexed { i, a ->
                    Button(a.label, icon = a.icon?.let { surfaceIcon(it) }, kind = if (i == 0 && f.action == null) ButtonKind.Primary else ButtonKind.Secondary) { onAction(a.action, emptyMap()) }
                }
            }
        }
    }
}

@Composable
fun TabsView(t: Block.Tabs) {
    val scope = LocalSurface.current
    val current = scope?.params?.get(t.param) ?: t.selected
    Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        t.items.forEach { tab ->
            Choice(current == tab.value, listOfNotNull(tab.label, tab.badge).joinToString(" · "), key = "tab:${t.param}:${tab.value}") {
                scope?.setParam(t.param, tab.value)
            }
        }
    }
}

/** A query typed with the TV's own keyboard, sent when the fingers rest; the page's own layout puts the app's keyboard beside the results instead. */
@Composable
fun SearchFieldView(s: Block.Search) {
    val scope = LocalSurface.current
    var query by remember(s.param) { mutableStateOf(scope?.params?.get(s.param) ?: s.value) }
    LaunchedEffect(query) {
        delay(s.debounceMs.coerceAtLeast(200).toLong())
        if (query.isEmpty() || query.length >= s.minLength) scope?.setParam(s.param, query)
    }
    var focused by remember { mutableStateOf(false) }
    dev.protoflix.tv.remote.PhoneTyping.Offer(s.placeholder.orEmpty(), query, active = focused) { query = it.take(200) }
    Box(
        Modifier
            .fillMaxWidth()
            .onFocusChanged { focused = it.hasFocus }
            .focusRing({ focused }, 12.dp)
            .clip(Tok.RMd)
            .background(Tok.Surface2)
            .padding(horizontal = 22.dp, vertical = 16.dp),
    ) {
        if (query.isEmpty()) T(s.placeholder.orEmpty(), Type.Title, Tok.TextDim, maxLines = 1)
        BasicTextField(query, { query = it.take(200) }, Modifier.fillMaxWidth(), textStyle = Type.Title.copy(color = Tok.Text), singleLine = true, cursorBrush = SolidColor(Tok.Text))
    }
}

@Composable
fun ChartView(c: Block.Chart) {
    val fx = LocalEffects.current
    val patch = LocalSurface.current?.patches?.get(c.id)
    val points = patch?.points ?: c.points
    val colour = accentColor(c.accent) ?: Tok.Info
    Column(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            T(c.label, Type.Label, Tok.TextSecondary, maxLines = 1)
            (patch?.value ?: c.value)?.let { T(it, Type.Numbers, Tok.Text, maxLines = 1) }
        }
        // A plain line, drawn once per change: no animation, no shadow, cheap on the smallest chipset.
        Canvas(Modifier.fillMaxWidth().height(120.dp).clip(Tok.RSm).background(Tok.Surface2)) {
            if (points.size < 2) return@Canvas
            val max = points.max().coerceAtLeast(0.0001f)
            val step = size.width / (points.size - 1)
            val path = Path()
            points.forEachIndexed { i, v ->
                val p = Offset(i * step, size.height - (v / max) * size.height * 0.9f)
                if (i == 0) path.moveTo(p.x, p.y) else path.lineTo(p.x, p.y)
            }
            drawPath(path, colour, style = Stroke(width = if (fx.dissolves) 4f else 3f, cap = StrokeCap.Round, join = StrokeJoin.Round))
        }
    }
}

@Composable
internal fun MetaLine(meta: List<MetaPair>) {
    if (meta.isEmpty()) return
    Row(horizontalArrangement = Arrangement.spacedBy(22.dp)) {
        meta.take(6).forEach { m ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                m.icon?.let { Icon(surfaceIcon(it), 18.dp, Tok.TextMuted) }
                T(m.label, Type.Small, Tok.TextMuted, maxLines = 1)
                T(m.value, Type.Small, Tok.TextSecondary, maxLines = 1)
            }
        }
    }
}

@Composable
internal fun ProgressWithLabel(p: Float, label: String?, tone: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        Box(Modifier.weight(1f)) { ProgressBar(p, toneColor(if (tone == "neutral") "progress" else tone)) }
        label?.let { T(it, Type.Small, Tok.TextSecondary, maxLines = 1) }
    }
}

@Composable
internal fun Badge(text: String, tone: String) {
    T(
        text, Type.Small.copy(color = Tok.OnContrast), maxLines = 1,
        modifier = Modifier.clip(Tok.RPill).background(if (tone == "neutral") Tok.Text else toneColor(tone)).padding(horizontal = 10.dp, vertical = 3.dp),
    )
}

/** The work a row is about: a poster beside it, or a backdrop. */
@Composable
internal fun MediaView(m: SurfaceMedia?, seed: String, big: Boolean = false) {
    val url = m?.image?.url ?: return
    val poster = m.shape == "poster"
    val square = m.shape == "square"
    val w = if (big) (if (poster) 220.dp else 420.dp) else (if (poster) 72.dp else 128.dp)
    Box(Modifier.width(w).aspectRatio(if (poster) 2f / 3f else if (square) 1f else 16f / 9f).clip(Tok.RSm).background(Tok.Surface3)) {
        Artwork(url, seed, ArtWidth.Small, Modifier.fillMaxSize())
    }
}

/** Something moving on its way, as a thin bar. */
@Composable
internal fun ProgressBar(p: Float, colour: Color) {
    Box(Modifier.fillMaxWidth().height(4.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
        Box(Modifier.fillMaxWidth(p.coerceIn(0f, 1f)).height(4.dp).background(colour))
    }
}

/** A row's actions, in a panel from the right edge: the remote cannot aim at small buttons inside a row. */
@Composable
fun RowActionsPanel(title: String, actions: List<RowAction>, primary: SurfaceAction?, onAction: (SurfaceAction) -> Unit) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(title, Type.H2, maxLines = 3, modifier = Modifier.padding(bottom = 8.dp))
        primary?.let { a ->
            Button(stringResource(R.string.action_open), Modifier.focusRequester(focus), kind = ButtonKind.Primary) { onAction(a) }
        }
        actions.take(4).forEachIndexed { i, a ->
            val m = if (primary == null && i == 0) Modifier.focusRequester(focus) else Modifier
            Button(a.label, m, icon = a.icon?.let { surfaceIcon(it) }, kind = if (a.action.destructive) ButtonKind.Secondary else if (primary == null && i == 0) ButtonKind.Primary else ButtonKind.Secondary) { onAction(a.action) }
        }
    }
}
