package dev.protoflix.mobile.surfaces

import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.core.surfaces.Block
import dev.protoflix.core.surfaces.MetaPair
import dev.protoflix.core.surfaces.RowAction
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceCard
import dev.protoflix.core.surfaces.SurfaceField
import dev.protoflix.core.surfaces.SurfaceImage
import dev.protoflix.core.surfaces.SurfaceRow
import dev.protoflix.core.surfaces.SurfaceStat
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.surface_update_needed
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.pathIcon
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import org.jetbrains.compose.resources.stringResource

/*
 * The blocks of versions 1 and 2, drawn for a thumb: rows the width of the screen, cards in a row that scrolls
 * sideways, a row's several actions in a sheet. Whatever moves is patched by id from the live route.
 */

/** A surface's icon: the module's own when it has one (ADR 0058), else its named one. */
fun surfaceIcon(s: SurfaceRef): ImageVector = pathIcon(s.icon_paths) ?: surfaceIcon(s.icon)

/** The icons of the contract (x-icons), in this app's set; an unknown one becomes a neutral one. */
fun surfaceIcon(name: String?): ImageVector = when (name) {
    "alert-triangle", "triangle-alert" -> Icons.TriangleAlert
    "bell" -> Icons.Bell
    "calendar" -> Icons.Calendar
    "check" -> Icons.Check
    "clock", "history" -> Icons.History
    "download" -> Icons.Download
    "film" -> Icons.Film
    "folder" -> Icons.Folder
    "image" -> Icons.Image
    "list" -> Icons.ListVideo
    "music" -> Icons.Music
    "pause" -> Icons.Pause
    "play" -> Icons.Play
    "plus" -> Icons.Plus
    "radio" -> Icons.Radio
    "refresh-cw" -> Icons.RefreshCw
    "search" -> Icons.Search
    "settings" -> Icons.Settings
    "sparkles", "star", "heart", "zap" -> if (name == "zap") Icons.Zap else Icons.Sparkles
    "subtitles" -> Icons.Captions
    "trash-2" -> Icons.Trash
    "tv" -> Icons.Tv
    "upload" -> Icons.Upload
    "user" -> Icons.User
    "users" -> Icons.Users
    "x" -> Icons.X
    else -> Icons.Info
}

fun toneColor(tone: String): Color = when (tone) {
    "ok" -> Tok.Success
    "progress" -> Tok.Info
    "warning" -> Tok.Warning
    "error" -> Tok.Danger
    else -> Tok.TextSecondary
}

/** The closed palette of the contract, in this app's tints. */
private fun accentColor(accent: String?): Color? = when (accent) {
    "blue" -> Tok.Info
    "teal" -> Color(0xFF2EC4B6)
    "green" -> Tok.Success
    "amber" -> Tok.Gold
    "orange" -> Tok.Warning
    "red" -> Tok.Accent
    "pink" -> Color(0xFFFF6FB5)
    "violet" -> Color(0xFF9D7CFF)
    "gray" -> Tok.TextMuted
    else -> null
}

/** One touch: several actions open a sheet, one way only is taken at once. */
private fun runOrMenu(scope: SurfaceScope?, title: String, actions: List<RowAction>, action: SurfaceAction?, onAction: OnSurfaceAction) {
    when {
        actions.isNotEmpty() && scope != null -> scope.openMenu(title, actions, action)
        action != null -> onAction(action, emptyMap())
    }
}

@Composable
private fun image(i: SurfaceImage?): String? = i?.url?.let { artUrl(LocalSession.current.server.orEmpty(), it, 0) }

@Composable
fun SurfaceBlock(b: Block, onAction: OnSurfaceAction) {
    when (b) {
        is Block.Header -> HeaderView(b, onAction)
        is Block.Feature -> FeatureView(b, onAction)
        is Block.Tabs -> TabsView(b)
        is Block.Search -> SearchView(b)
        is Block.Chart -> ChartView(b)
        is Block.Section -> Column(Modifier.fillMaxWidth().padding(top = Tok.Sp5, bottom = Tok.Sp2)) {
            b.title?.let { T(it, Type.Heading, maxLines = 2) }
            b.subtitle?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 3) }
            if (b.title != null || b.subtitle != null) Spacer(Modifier.height(Tok.Sp3))
            b.blocks.forEach { SurfaceBlock(it, onAction) }
        }
        is Block.Rows -> Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            b.items.forEach { RowView(it, onAction) }
        }
        is Block.Cards -> CardsView(b, onAction)
        is Block.Stats -> StatsView(b.items)
        is Block.Text -> T(b.text, Type.Body, Tok.TextSecondary, Modifier.padding(vertical = Tok.Sp2))
        is Block.Actions -> FlowRow(
            Modifier.fillMaxWidth().padding(vertical = Tok.Sp2),
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) {
            b.items.forEach { a ->
                Button(
                    a.label, { a.action?.let { onAction(it, emptyMap()) } },
                    kind = if (a.style == "primary" || a.style == "selected") ButtonKind.Contrast else ButtonKind.Secondary,
                    icon = a.icon?.let { surfaceIcon(it) }, enabled = a.action != null,
                )
            }
        }
        is Block.Form -> FormView(b, onAction)
        is Block.Empty -> Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp6)) {
            T(b.title, Type.Large, Tok.TextSecondary, maxLines = 2)
            b.text?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 4) }
        }
        is Block.Notice -> NoticeLine(b.text, b.tone)
        Block.UpdateNeeded -> NoticeLine(stringResource(Res.string.surface_update_needed), "neutral")
    }
}

@Composable
private fun NoticeLine(text: String, tone: String) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = Tok.Sp2).clip(Tok.RMd).background(Tok.Surface1).padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(if (tone == "warning" || tone == "error") Icons.TriangleAlert else Icons.Info, size = 18.dp, tint = toneColor(tone))
        Spacer(Modifier.width(Tok.Sp3))
        T(text, Type.Small, Tok.TextSecondary)
    }
}

@Composable
private fun StatsView(items: List<SurfaceStat>) {
    val patches = LocalSurface.current?.patches
    FlowRow(
        Modifier.fillMaxWidth().padding(vertical = Tok.Sp2),
        horizontalArrangement = Arrangement.spacedBy(Tok.Sp6), verticalArrangement = Arrangement.spacedBy(Tok.Sp3),
    ) {
        items.forEach { s ->
            val live = s.id?.let { patches?.get(it) }
            val tone = live?.tone ?: s.tone
            Column {
                T(live?.value ?: s.value, Type.Heading, if (tone == "neutral") Tok.Text else toneColor(tone), maxLines = 1)
                T(s.label, Type.Caption, Tok.TextMuted, maxLines = 1)
            }
        }
    }
}

@Composable
private fun MetaLine(meta: List<MetaPair>) {
    if (meta.isEmpty()) return
    T(meta.joinToString(" · ") { if (it.label.isBlank()) it.value else "${it.label} ${it.value}" }, Type.Caption, Tok.TextDim, maxLines = 2)
}

@Composable
private fun Progress(p: Float, label: String?, tone: String) {
    Row(Modifier.fillMaxWidth().padding(top = Tok.Sp1), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.weight(1f).height(4.dp).clip(Tok.RPill).background(Tok.Surface3)) {
            Box(Modifier.fillMaxWidth(p.coerceIn(0f, 1f)).height(4.dp).background(if (tone == "neutral") Tok.Info else toneColor(tone)))
        }
        label?.let {
            Spacer(Modifier.width(Tok.Sp2))
            T(it, Type.Caption, Tok.TextMuted, maxLines = 1)
        }
    }
}

@Composable
private fun Badge(text: String, tone: String, modifier: Modifier = Modifier) {
    T(
        text, Type.Tiny, if (tone == "neutral") Tok.OnContrast else Tok.Bg,
        modifier.clip(Tok.RPill).background(if (tone == "neutral") Tok.Text else toneColor(tone)).padding(horizontal = 8.dp, vertical = 2.dp),
        maxLines = 1,
    )
}

/** A row: what it is, how it goes, and on its right a value; a row with several actions opens a sheet. */
@Composable
private fun RowView(r: SurfaceRow, onAction: OnSurfaceAction) {
    val scope = LocalSurface.current
    val live = r.id.takeIf { r.live }?.let { scope?.patches?.get(it) }
    val tone = live?.tone ?: r.tone
    val detail = live?.detail ?: r.detail
    val progress = live?.progress ?: r.progress
    val acts = r.actions.isNotEmpty() || r.action != null
    Row(
        Modifier
            .fillMaxWidth()
            .clip(Tok.RMd)
            .background(Tok.Surface1)
            .clickable(enabled = acts, role = Role.Button, onClickLabel = r.title) { runOrMenu(scope, r.title, r.actions, r.action, onAction) }
            .padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val pic = image(r.media?.image ?: r.image)
        if (pic != null) {
            val poster = r.media?.shape == "poster"
            Art(pic, Modifier.width(if (poster) 48.dp else 96.dp).aspectRatio(if (poster) 2f / 3f else 16f / 9f).clip(Tok.RSm))
            Spacer(Modifier.width(Tok.Sp3))
        }
        Column(Modifier.weight(1f)) {
            T(r.title, Type.Label, maxLines = 2)
            detail?.let { T(it, Type.Small, if (tone == "error") Tok.Danger else Tok.TextMuted, maxLines = 2) }
            MetaLine(r.meta)
            progress?.let { Progress(it, live?.progress_label ?: r.progress_label, tone) }
        }
        (live?.value ?: r.value)?.let {
            Spacer(Modifier.width(Tok.Sp2))
            T(it, Type.Small, Tok.TextSecondary, maxLines = 1)
        }
        if (r.actions.isNotEmpty()) Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextMuted)
    }
}

@Composable
private fun CardsView(b: Block.Cards, onAction: OnSurfaceAction) {
    val (width, ratio) = when (b.shape) {
        "wide" -> 220.dp to 16f / 9f
        "square" -> 132.dp to 1f
        else -> 112.dp to 2f / 3f
    }
    LazyRow(
        Modifier.fillMaxWidth().padding(vertical = Tok.Sp2),
        horizontalArrangement = Arrangement.spacedBy(Tok.Sp3), contentPadding = PaddingValues(end = Tok.Gutter),
    ) {
        // The index makes each key unique: a module that sends the same id twice must not bring the page down.
        itemsIndexed(b.items, key = { i, it -> "$i:" + it.id.ifBlank { it.title } }) { _, it -> CardView(it, width, ratio, onAction) }
    }
}

@Composable
private fun CardView(c: SurfaceCard, width: Dp, ratio: Float, onAction: OnSurfaceAction) {
    val scope = LocalSurface.current
    val live = c.id.takeIf { c.live }?.let { scope?.patches?.get(it) }
    val tone = live?.tone ?: c.tone
    Column(
        Modifier.width(width).clickable(enabled = c.action != null || c.actions.isNotEmpty(), role = Role.Button, onClickLabel = c.title) {
            runOrMenu(scope, c.title, c.actions, c.action, onAction)
        },
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(ratio).clip(Tok.RMd)) {
            Art(image(c.media?.image ?: c.image), Modifier.fillMaxSize())
            (live?.badge ?: c.badge)?.let { Badge(it, tone, Modifier.align(Alignment.TopStart).padding(Tok.Sp2)) }
            (live?.progress ?: c.progress)?.let { ProgressLine(it, Modifier.align(Alignment.BottomStart)) }
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(c.title, Type.Small, Tok.TextSecondary, maxLines = 2)
        (live?.detail ?: c.subtitle)?.let { T(it, Type.Caption, Tok.TextDim, maxLines = 1) }
    }
}

@Composable
private fun HeaderView(h: Block.Header, onAction: OnSurfaceAction) {
    val accent = accentColor(h.accent) ?: Tok.Surface3
    val patches = LocalSurface.current?.patches
    Box(Modifier.fillMaxWidth().padding(bottom = Tok.Sp3).clip(Tok.RLg)) {
        val art = image(h.art)
        if (art != null) {
            Art(art, Modifier.matchParentSize())
            Box(Modifier.matchParentSize().background(Brush.verticalGradient(0f to Color.Transparent, 1f to Tok.Bg.copy(alpha = 0.95f))))
        } else {
            Box(Modifier.matchParentSize().background(Brush.linearGradient(listOf(accent.copy(alpha = 0.45f), Tok.Surface1))))
        }
        Column(Modifier.fillMaxWidth().padding(Tok.Sp5).padding(top = if (art != null) 96.dp else 0.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                h.icon?.let {
                    Icon(surfaceIcon(it), size = 28.dp)
                    Spacer(Modifier.width(Tok.Sp3))
                }
                T(h.title, Type.Title, maxLines = 2)
            }
            h.subtitle?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 3) }
            if (h.stats.isNotEmpty()) {
                Spacer(Modifier.height(Tok.Sp3))
                StatsView(h.stats.take(6).map { s -> s.id?.let { id -> patches?.get(id)?.value?.let { s.copy(value = it) } } ?: s })
            }
            if (h.actions.isNotEmpty()) {
                Spacer(Modifier.height(Tok.Sp3))
                FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                    h.actions.take(4).forEachIndexed { i, a ->
                        Button(a.label, { onAction(a.action, emptyMap()) }, kind = if (i == 0) ButtonKind.Contrast else ButtonKind.Secondary, icon = a.icon?.let { surfaceIcon(it) })
                    }
                }
            }
        }
    }
}

@Composable
private fun FeatureView(f: Block.Feature, onAction: OnSurfaceAction) {
    val scope = LocalSurface.current
    val patch = scope?.patches?.get(f.id)
    val tone = patch?.tone ?: f.tone
    Column(
        Modifier.fillMaxWidth().padding(vertical = Tok.Sp2).clip(Tok.RLg).background(Tok.Surface1)
            .clickable(enabled = f.action != null || f.actions.isNotEmpty(), role = Role.Button) { runOrMenu(scope, f.title, f.actions, f.action, onAction) },
    ) {
        val pic = image(f.art ?: f.media?.image)
        if (pic != null) Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f)) {
            Art(pic, Modifier.fillMaxSize())
            (patch?.badge ?: f.badge)?.let { Badge(it, tone, Modifier.align(Alignment.TopStart).padding(Tok.Sp3)) }
        }
        Column(Modifier.padding(Tok.Sp4)) {
            if (pic == null) (patch?.badge ?: f.badge)?.let { Badge(it, tone); Spacer(Modifier.height(Tok.Sp2)) }
            T(f.title, Type.Heading, maxLines = 2)
            (patch?.detail ?: f.subtitle)?.let { T(it, Type.Small, Tok.TextSecondary, maxLines = 2) }
            f.text?.let { T(it, Type.Body, Tok.TextSecondary, Modifier.padding(top = Tok.Sp2), maxLines = 6) }
            MetaLine(f.meta)
            (patch?.progress ?: f.progress)?.let { Progress(it, patch?.progress_label ?: f.progressLabel, tone) }
            if (f.actions.isNotEmpty()) {
                Spacer(Modifier.height(Tok.Sp3))
                FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                    f.actions.take(4).forEachIndexed { i, a ->
                        Button(a.label, { onAction(a.action, emptyMap()) }, kind = if (i == 0) ButtonKind.Contrast else ButtonKind.Secondary, icon = a.icon?.let { surfaceIcon(it) })
                    }
                }
            }
        }
    }
}

/** A choice that sets a parameter of the page, which is then read again. */
@Composable
private fun TabsView(b: Block.Tabs) {
    val scope = LocalSurface.current
    val selected = scope?.params?.get(b.param) ?: b.selected
    LazyRow(Modifier.fillMaxWidth().padding(vertical = Tok.Sp2), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        itemsIndexed(b.items, key = { i, it -> "$i:" + it.value }) { _, t ->
            val on = t.value == selected
            T(
                listOfNotNull(t.label, t.badge).joinToString(" · "), Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                Modifier.clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface2)
                    .clickable(role = Role.Tab) { scope?.setParam(b.param, t.value) }.padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                maxLines = 1,
            )
        }
    }
}

/** A query set as a parameter of the page once the fingers rest; its results are the blocks after it. */
@Composable
private fun SearchView(b: Block.Search) {
    val scope = LocalSurface.current
    var query by remember(b.param) { mutableStateOf(scope?.params?.get(b.param) ?: b.value) }
    LaunchedEffect(query) {
        delay(b.debounceMs.coerceAtLeast(200).toLong())
        if (query != (scope?.params?.get(b.param) ?: b.value) && (query.isEmpty() || query.length >= b.minLength)) scope?.setParam(b.param, query)
    }
    Field("", query, { query = it.take(200) }, Modifier.fillMaxWidth().padding(vertical = Tok.Sp2), placeholder = b.placeholder, ime = ImeAction.Search)
}

/** A curve at a regular step, its last value beside its label. */
@Composable
private fun ChartView(c: Block.Chart) {
    val patch = LocalSurface.current?.patches?.get(c.id)
    val points = patch?.points ?: c.points
    val tint = accentColor(c.accent) ?: Tok.Info
    Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp2).clip(Tok.RMd).background(Tok.Surface1).padding(Tok.Sp3)) {
        Row {
            T(c.label, Type.Small, Tok.TextSecondary, Modifier.weight(1f), maxLines = 1)
            (patch?.value ?: c.value)?.let { T(listOfNotNull(it, c.unit).joinToString(" "), Type.Label, maxLines = 1) }
        }
        Spacer(Modifier.height(Tok.Sp2))
        Canvas(Modifier.fillMaxWidth().height(72.dp)) {
            if (points.size < 2) return@Canvas
            val top = points.max().coerceAtLeast(0.0001f)
            val step = size.width / (points.size - 1)
            val path = Path()
            points.forEachIndexed { i, v ->
                val o = Offset(i * step, size.height * (1f - (v / top).coerceIn(0f, 1f)))
                if (i == 0) path.moveTo(o.x, o.y) else path.lineTo(o.x, o.y)
            }
            drawPath(path, tint, style = Stroke(width = 2.dp.toPx()))
        }
    }
}

/** The fields of the settings' types; the values go with the submit's action. */
@Composable
private fun FormView(f: Block.Form, onAction: OnSurfaceAction) {
    val values = remember(f) { androidx.compose.runtime.mutableStateMapOf<String, JsonElement>().apply { f.fields.forEach { fd -> fd.value?.let { put(fd.key, it) } } } }
    Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
        f.fields.forEach { fd -> FieldView(fd, values[fd.key]) { values[fd.key] = it } }
        f.submit?.let { s ->
            val missing = f.fields.any { it.required && (values[it.key] as? JsonPrimitive)?.contentOrNull.isNullOrEmpty() }
            Button(s.label, { s.action?.let { onAction(it, bounded(f, values.toMap())) } }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = !missing && s.action != null)
        }
    }
}

/** The numbers of a form within their bounds, as the module declared them. */
private fun bounded(f: Block.Form, values: Map<String, JsonElement>): Map<String, JsonElement> = values.mapValues { (k, v) ->
    val fd = f.fields.firstOrNull { it.key == k && it.type == "int" } ?: return@mapValues v
    val n = (v as? JsonPrimitive)?.intOrNull ?: return@mapValues v
    JsonPrimitive(n.coerceIn(fd.min ?: Int.MIN_VALUE, fd.max ?: Int.MAX_VALUE))
}

@Composable
private fun FieldView(fd: SurfaceField, value: JsonElement?, set: (JsonElement) -> Unit) {
    val p = value as? JsonPrimitive
    when (fd.type) {
        "bool" -> {
            val on = p?.booleanOrNull ?: false
            Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(role = Role.Switch) { set(JsonPrimitive(!on)) }, verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    T(fd.label, Type.Body)
                    fd.help?.let { T(it, Type.Caption, Tok.TextMuted) }
                }
                Box(Modifier.width(44.dp).height(26.dp).clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface3).padding(3.dp), contentAlignment = if (on) Alignment.CenterEnd else Alignment.CenterStart) {
                    Box(Modifier.size(20.dp).clip(Tok.RPill).background(if (on) Tok.OnContrast else Tok.TextSecondary))
                }
            }
        }
        "choice" -> Column {
            T(fd.label, Type.Small, Tok.TextSecondary)
            Spacer(Modifier.height(Tok.Sp2))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                fd.choices.forEach { c ->
                    val on = p?.contentOrNull == c.value
                    T(
                        c.label, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                        Modifier.clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface2).border(1.dp, Tok.BorderSubtle, Tok.RPill)
                            .clickable(role = Role.RadioButton) { set(JsonPrimitive(c.value)) }.padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                        maxLines = 1,
                    )
                }
            }
            fd.help?.let { T(it, Type.Caption, Tok.TextMuted) }
        }
        "int" -> Column {
            // What is typed stays as typed; the form keeps the number within its bounds when it is sent.
            // Kept per field as the module defines it: a refresh that changes the field starts again from its value.
            var text by remember(fd) { mutableStateOf(p?.intOrNull?.toString() ?: p?.contentOrNull.orEmpty()) }
            Field(fd.label, text, { t ->
                text = t.filterIndexed { i, c -> c.isDigit() || (c == '-' && i == 0) }.take(10)
                set(text.toIntOrNull()?.let { JsonPrimitive(it) } ?: JsonPrimitive(""))
            }, Modifier.fillMaxWidth(), keyboard = KeyboardType.Number)
            fd.help?.let { T(it, Type.Caption, Tok.TextMuted) }
        }
        "text" -> Column {
            Field(fd.label, p?.contentOrNull.orEmpty(), { t -> set(JsonPrimitive(t.take(fd.max_length ?: 500))) }, Modifier.fillMaxWidth())
            fd.help?.let { T(it, Type.Caption, Tok.TextMuted) }
        }
        else -> Unit // a type this version does not know: the web fills it
    }
}
