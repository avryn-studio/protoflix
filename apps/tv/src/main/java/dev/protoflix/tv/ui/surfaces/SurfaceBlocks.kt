package dev.protoflix.tv.ui.surfaces

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.surfaces.Block
import dev.protoflix.core.surfaces.SurfaceAction
import dev.protoflix.core.surfaces.SurfaceCard
import dev.protoflix.core.surfaces.SurfaceField
import dev.protoflix.core.surfaces.SurfaceRow
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.SettingRow
import dev.protoflix.tv.ui.design.Switch
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.design.bleed
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull

/*
 * The blocks of ADR 0030, drawn as the rest of the app: the same rows, cards, buttons and focus. A module chooses
 * what it says, never how it looks; a tone is a colour beside words that already say the state.
 */

/** Something a block asks for, with a form's values when it comes from one. */
typealias OnSurfaceAction = (SurfaceAction, Map<String, JsonElement>) -> Unit

/**
 * A module's own icon (ADR 0058), drawn like the app's: stroke only, round caps, the text's colour. Paths the server
 * already checked; one that still fails to parse, or none, falls back to the named [name].
 */
fun surfaceIcon(name: String?, paths: List<String>): ImageVector {
    if (paths.isEmpty()) return surfaceIcon(name)
    val key = paths.take(8).joinToString(" ")
    return ownIcons.getOrPut(key) { runCatching { dev.protoflix.tv.ui.design.lucide(key) }.getOrNull() ?: return surfaceIcon(name) }
}

private val ownIcons = java.util.concurrent.ConcurrentHashMap<String, ImageVector>()

/** The icons a module may name, from the fixed list of the contract; any other is a neutral one. */
fun surfaceIcon(name: String?): ImageVector = when (name) {
    "house", "home" -> Icons.House
    "clapperboard", "film" -> Icons.Clapperboard
    "tv" -> Icons.Tv
    "radio" -> Icons.Radio
    "search" -> Icons.Search
    "settings" -> Icons.Settings
    "bookmark" -> Icons.Bookmark
    "play" -> Icons.Play
    "pause" -> Icons.Pause
    "info" -> Icons.Info
    "plus" -> Icons.Plus
    "check", "circle-check" -> Icons.Check
    "list" -> Icons.ListVideo
    "subtitles" -> Icons.Captions
    "clock" -> Icons.History
    "rotate-ccw" -> Icons.RotateCcw
    "rotate-cw" -> Icons.RotateCw
    "refresh-cw" -> Icons.RefreshCw
    "captions" -> Icons.Captions
    "gauge" -> Icons.Gauge
    "list-video" -> Icons.ListVideo
    "skip-forward" -> Icons.SkipForward
    "skip-back" -> Icons.SkipBack
    "x" -> Icons.X
    "sparkles" -> Icons.Sparkles
    "server" -> Icons.Server
    "user" -> Icons.User
    "users" -> Icons.Users
    "history" -> Icons.History
    "triangle-alert", "alert-triangle", "alert" -> Icons.TriangleAlert
    "wifi-off" -> Icons.WifiOff
    "languages" -> Icons.Languages
    "lock" -> Icons.Lock
    "layers" -> Icons.Layers
    "folder-lock" -> Icons.FolderLock
    "trash", "trash-2" -> Icons.Trash2
    "delete" -> Icons.Delete
    "image" -> Icons.Image
    "zap" -> Icons.Zap
    "music" -> Icons.Music
    "download" -> Icons.Download
    else -> Icons.Layers
}

fun toneColor(tone: String): Color = when (tone) {
    "ok" -> Tok.Success
    "progress" -> Tok.Info
    "warning" -> Tok.Warning
    "error" -> Tok.Danger
    else -> Tok.TextMuted
}

/** The blocks of a page, one lazy item per row: a list of 200 costs only what is on screen. */
fun LazyListScope.surfaceItems(blocks: List<Block>, onAction: OnSurfaceAction, path: String = "b") {
    blocks.forEachIndexed { i, b ->
        val key = "$path.$i"
        when (b) {
            is Block.Section -> {
                if (b.title != null || b.subtitle != null) item(key = "$key.head") { SectionHead(b.title, b.subtitle) }
                surfaceItems(b.blocks, onAction, key)
            }
            is Block.Rows -> items(b.items.size, key = { j -> "$key.${b.items[j].id.ifBlank { j.toString() }}" }) { j -> SurfaceRowView(b.items[j], onAction) }
            else -> item(key = key) { SurfaceBlock(b, onAction) }
        }
    }
}

/** The same blocks in a plain column, for a section of a page that scrolls on its own (a title page). */
@Composable
fun SurfaceColumn(blocks: List<Block>, onAction: OnSurfaceAction, maxRows: Int = 20) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        for (b in blocks) when (b) {
            is Block.Section -> {
                if (b.title != null || b.subtitle != null) SectionHead(b.title, b.subtitle)
                SurfaceColumn(b.blocks, onAction, maxRows)
            }
            is Block.Rows -> b.items.take(maxRows).forEach { SurfaceRowView(it, onAction) }
            else -> SurfaceBlock(b, onAction)
        }
    }
}

@Composable
private fun SectionHead(title: String?, subtitle: String?) {
    Column(Modifier.padding(top = 20.dp, bottom = 6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        title?.let { T(it, Type.Title, maxLines = 1) }
        subtitle?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
    }
}

@Composable
fun SurfaceBlock(b: Block, onAction: OnSurfaceAction) {
    when (b) {
        is Block.Cards -> CardsView(b, onAction)
        is Block.Stats -> Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(48.dp)) {
            val patches = LocalSurface.current?.patches
            b.items.forEach { s ->
                val live = s.id?.takeIf { s.live }?.let { patches?.get(it) }
                val tone = live?.tone ?: s.tone
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    T(live?.value ?: s.value, Type.H2.copy(color = if (tone == "neutral") Tok.Text else toneColor(tone)), maxLines = 1)
                    T(s.label, Type.Small, Tok.TextMuted, maxLines = 1)
                }
            }
        }
        is Block.Text -> T(b.text, Type.Body, Tok.TextSecondary, modifier = Modifier.width(1100.dp).padding(vertical = 4.dp), maxLines = 8)
        is Block.Actions -> Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            b.items.forEach { a ->
                val run = { a.action?.let { onAction(it, emptyMap()) }; Unit }
                if (a.style == "selected") Choice(true, a.label, onClick = run)
                else Button(a.label, icon = a.icon?.let { surfaceIcon(it) }, kind = if (a.style == "primary") ButtonKind.Primary else ButtonKind.Secondary, onClick = run)
            }
        }
        is Block.Form -> FormView(b, onAction)
        is Block.Empty -> Column(Modifier.padding(vertical = 24.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            T(b.title, Type.Title, Tok.TextSecondary, maxLines = 2)
            b.text?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 3) }
        }
        is Block.Notice -> NoticeLine(b.text, b.tone)
        Block.UpdateNeeded -> NoticeLine(stringResource(R.string.surface_update_needed), "neutral")
        is Block.Header -> HeaderView(b, onAction)
        is Block.Feature -> FeatureView(b, onAction)
        is Block.Tabs -> TabsView(b)
        is Block.Search -> SearchFieldView(b)
        is Block.Chart -> ChartView(b)
        is Block.Section, is Block.Rows -> SurfaceColumn(listOf(b), onAction)
    }
}

@Composable
private fun NoticeLine(text: String, tone: String) {
    Row(Modifier.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(if (tone == "warning" || tone == "error") Icons.TriangleAlert else Icons.Info, 24.dp, if (tone == "neutral") Tok.TextMuted else toneColor(tone))
        T(text, Type.Small, Tok.TextSecondary, maxLines = 3)
    }
}

/** A row: what it is, how it goes, and on its right a value; every row is reached, only one with an action opens. */
@Composable
fun SurfaceRowView(r: SurfaceRow, onAction: OnSurfaceAction) {
    val scope = LocalSurface.current
    // What moves comes from the live route, by id; the rest stays as the page gave it.
    val live = r.id.takeIf { r.live }?.let { scope?.patches?.get(it) }
    val tone = live?.tone ?: r.tone
    val detail = live?.detail ?: r.detail
    val progress = live?.progress ?: r.progress
    Row(
        Modifier
            .fillMaxWidth()
            .tvPress("srow:${r.id}:${r.title}", radius = 14.dp, grow = 1.01f) { runOrMenu(scope, r.title, r.actions, r.action, onAction) }
            .clip(Tok.RMd)
            .background(Tok.Surface2)
            .padding(horizontal = 24.dp, vertical = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        if (r.media != null) MediaView(r.media, r.id.ifBlank { r.title })
        else r.image?.url?.let { url ->
            Box(Modifier.size(128.dp, 72.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(url, r.id.ifBlank { r.title }, ArtWidth.Small, Modifier.fillMaxSize()) }
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            T(r.title, Type.Label, maxLines = 1)
            detail?.let { T(it, Type.Small, if (tone == "error") Tok.Danger else Tok.TextMuted, maxLines = 1) }
            MetaLine(r.meta)
            progress?.let { ProgressWithLabel(it, live?.progress_label ?: r.progress_label, tone) }
        }
        (live?.value ?: r.value)?.let { T(it, Type.Numbers, Tok.TextSecondary, maxLines = 1) }
        // A row that opens a panel says so, the way the app marks what leads on.
        if (r.actions.isNotEmpty()) Icon(Icons.ChevronRight, 24.dp, Tok.TextMuted)
    }
}

@Composable
private fun ProgressLine(p: Float, colour: Color) {
    Box(Modifier.fillMaxWidth().height(4.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = p.coerceIn(0f, 1f)
                    transformOrigin = TransformOrigin(0f, 0.5f)
                }
                .background(colour),
        )
    }
}

@Composable
private fun CardsView(b: Block.Cards, onAction: OnSurfaceAction) {
    val (width, ratio) = when (b.shape) {
        "poster" -> 200.dp to 2f / 3f
        "square" -> 232.dp to 1f
        else -> 400.dp to 16f / 9f
    }
    LazyRow(Modifier.bleed(start = Tok.RingRoom - 4.dp, end = Tok.RingRoom - 4.dp), contentPadding = PaddingValues(vertical = 12.dp, horizontal = Tok.RingRoom), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        items(b.items, key = { it.id.ifBlank { it.title } }) { c -> CardView(c, width, ratio, onAction) }
    }
}

@Composable
private fun CardView(c: SurfaceCard, width: androidx.compose.ui.unit.Dp, ratio: Float, onAction: OnSurfaceAction) {
    val scope = LocalSurface.current
    val live = c.id.takeIf { c.live }?.let { scope?.patches?.get(it) }
    Column(Modifier.width(width).liftFocus(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Box(
            Modifier
                .tvPress("scard:${c.id}:${c.title}", radius = 14.dp) { runOrMenu(scope, c.title, c.actions, c.action, onAction) }
                .fillMaxWidth()
                .aspectRatio(ratio)
                .clip(Tok.RMd)
                .background(Tok.Surface2),
        ) {
            Artwork(c.image?.url ?: c.media?.image?.url, c.id.ifBlank { c.title }, ArtWidth.Small, Modifier.fillMaxSize())
            (live?.badge ?: c.badge)?.let {
                T(
                    it, Type.Small.copy(color = Tok.OnContrast), maxLines = 1,
                    modifier = Modifier.align(Alignment.TopStart).padding(10.dp).clip(Tok.RPill).background(if (c.tone == "neutral") Tok.Text else toneColor(c.tone)).padding(horizontal = 10.dp, vertical = 3.dp),
                )
            }
            (live?.progress ?: c.progress)?.let { Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(10.dp)) { ProgressLine(it, toneColor("progress")) } }
        }
        T(c.title, Type.Label, maxLines = 1)
        (live?.detail ?: c.subtitle)?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
        (live?.progress_label ?: c.progress_label)?.let { T(it, Type.Small, Tok.TextSecondary, maxLines = 1) }
    }
}

/** A form's fields as the app's settings rows; a text is typed with the TV's own keyboard. */
@Composable
private fun FormView(f: Block.Form, onAction: OnSurfaceAction) {
    val values = remember(f) { mutableStateMapOf<String, JsonElement>().apply { f.fields.forEach { fd -> fd.value?.let { put(fd.key, it) } } } }
    Column(Modifier.width(1100.dp).padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        f.fields.forEach { field -> FieldView(field, values[field.key]) { values[field.key] = it } }
        val ready = f.fields.none { it.required && (values[it.key] as? JsonPrimitive)?.contentOrNull.isNullOrBlank() }
        f.submit?.let { s ->
            Button(s.label.ifBlank { stringResource(R.string.surface_submit) }, Modifier.padding(top = 8.dp), kind = ButtonKind.Primary) {
                if (ready) s.action?.let { onAction(it, values.toMap()) }
            }
        }
    }
}

@Composable
private fun FieldView(f: SurfaceField, value: JsonElement?, set: (JsonElement) -> Unit) {
    val prim = value as? JsonPrimitive
    when (f.type) {
        "bool" -> {
            val on = prim?.booleanOrNull ?: false
            SettingRow(f.label, trailing = { Switch(on) }) { set(JsonPrimitive(!on)) }
        }
        "int" -> {
            val n = prim?.intOrNull ?: f.min ?: 0
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                T(f.label, Type.Title, modifier = Modifier.width(420.dp), maxLines = 1)
                Choice(false, "−") { set(JsonPrimitive((n - 1).coerceAtLeast(f.min ?: Int.MIN_VALUE))) }
                T(n.toString(), Type.Title, modifier = Modifier.width(80.dp), maxLines = 1)
                Choice(false, "+") { set(JsonPrimitive((n + 1).coerceAtMost(f.max ?: Int.MAX_VALUE))) }
            }
        }
        "choice" -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            T(f.label, Type.Title, modifier = Modifier.width(420.dp), maxLines = 1)
            f.choices.forEach { c -> Choice(prim?.contentOrNull == c.value, c.label) { set(JsonPrimitive(c.value)) } }
        }
        else -> Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            T(f.label + if (f.required) " *" else "", Type.Title, maxLines = 1)
            f.help?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 2) }
            // The field takes focus itself, so OK opens the TV's keyboard; the ring is the app's.
            var focused by remember { mutableStateOf(false) }
            val type: (String) -> Unit = { set(JsonPrimitive(it.take(f.max_length ?: 200))) }
            // Plain text only: a type this app does not know may be a secret.
            if (f.type == "text") dev.protoflix.tv.remote.PhoneTyping.Offer(f.label, prim?.contentOrNull.orEmpty(), active = focused, set = type)
            BasicTextField(
                prim?.contentOrNull.orEmpty(),
                type,
                Modifier
                    .fillMaxWidth()
                    .onFocusChanged { focused = it.isFocused }
                    .focusRing({ focused }, 12.dp)
                    .clip(Tok.RMd)
                    .background(Tok.Surface2)
                    .padding(horizontal = 22.dp, vertical = 16.dp),
                textStyle = Type.Title.copy(color = Tok.Text),
                singleLine = true,
                cursorBrush = SolidColor(Tok.Text),
            )
        }
    }
}
