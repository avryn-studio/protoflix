package dev.protoflix.tv.ui.screens

import androidx.compose.foundation.border
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.liveArrival
import dev.protoflix.tv.ui.design.arrivingOf
import dev.protoflix.tv.ui.design.ArrivalOverlay
import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.ProgressFoot
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.liftFocus

fun formatDuration(context: Context, ms: Long): String {
    val minutes = ms / 60000
    // A clip under a minute is not '0 min'.
    if (minutes == 0L) return context.getString(R.string.duration_seconds, (ms / 1000).coerceAtLeast(1))
    return if (minutes >= 60) context.getString(R.string.duration_hours, minutes / 60, minutes % 60)
    else context.getString(R.string.duration_minutes, minutes)
}

fun formatClock(ms: Long): String {
    val s = (ms.coerceAtLeast(0) / 1000).toInt()
    return if (s >= 3600) "%d:%02d:%02d".format(s / 3600, s % 3600 / 60, s % 60) else "%d:%02d".format(s / 60, s % 60)
}

/** How long, or how many: only what the server knows. */
fun extent(item: Item, context: Context): String? {
    // Read once: the shapes live in core, another module, so the compiler no longer trusts a second read.
    val count = item.child_count
    val duration = item.duration_ms
    return when {
        item.kind == "series" && count != null -> context.resources.getQuantityString(R.plurals.seasons, count, count)
        item.kind == "season" && count != null -> context.resources.getQuantityString(R.plurals.episodes, count, count)
        duration != null && duration > 0 -> formatDuration(context, duration)
        else -> null
    }
}

/** A poster card for grids: the image, its title under it, a progress foot if started. */
@Composable
fun PosterCard(item: Item, key: String, default: Boolean = false, onFocus: () -> Unit, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Box(
            Modifier
                .tvPress(key, default, radius = 14.dp, onFocus = onFocus, onClick = onClick)
                .fillMaxWidth()
                .aspectRatio(2f / 3f)
                .clip(Tok.RMd),
        ) {
            Artwork(item.poster?.url ?: item.backdrop?.url, item.id, ArtWidth.Small, Modifier.fillMaxSize(), off = item.origin?.offline == true)
            if (item.poster == null && item.backdrop == null) {
                Box(Modifier.fillMaxSize().padding(16.dp), contentAlignment = Alignment.BottomStart) { T(item.title, Type.Title, maxLines = 3) }
            }
            val p = item.progress
            val duration = item.duration_ms
            if (p != null && !p.completed && duration != null && duration > 0) {
                ProgressFoot(p.position_ms.toFloat() / duration, Modifier.align(Alignment.BottomStart))
            }
            liveArrival(item.id, item.availability, item.arrival)?.let { ArrivalOverlay(it.percent, 92.dp) }
            // Shared by another ProtoFlix (ADR 0050): whose, as on the web.
            item.origin?.peer_name?.takeIf { it.isNotBlank() }?.let { who ->
                T(
                    if (item.origin?.offline == true) stringResource(R.string.shared_offline, who) else who, Type.Small, Color.White, maxLines = 1,
                    modifier = Modifier.align(Alignment.TopEnd).padding(10.dp).clip(Tok.RPill)
                        .background(Color.Black.copy(alpha = 0.62f)).padding(horizontal = 12.dp, vertical = 4.dp),
                )
            }
        }
        T(item.title, Type.Small, Tok.TextSecondary, maxLines = 1)
    }
}

/** A 16:9 card: episodes, channels and anything with a still. Copy on a shade at its foot. */
@Composable
fun StillCard(
    url: String?,
    seed: String,
    title: String,
    subtitle: String?,
    key: String,
    default: Boolean = false,
    progress: Float = 0f,
    width: Dp = 430.dp,
    arrival: dev.protoflix.core.api.Arrival? = null,
    onFocus: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    Box(
        Modifier
            .tvPress(key, default, radius = 18.dp, onFocus = onFocus, onClick = onClick)
            .size(width, width * 9f / 16f)
            .clip(Tok.RLg),
    ) {
        Artwork(url, seed, ArtWidth.Medium, Modifier.fillMaxSize())
        Box(
            Modifier.fillMaxSize().drawWithCache {
                val shade = Brush.verticalGradient(0.38f to Color.Transparent, 0.68f to Tok.Bg.copy(alpha = 0.55f), 1f to Tok.Bg.copy(alpha = 0.92f))
                onDrawBehind { drawRect(shade) }
            },
        )
        Column(Modifier.align(Alignment.BottomStart).padding(start = 20.dp, end = 20.dp, bottom = 18.dp)) {
            T(title, Type.Title, maxLines = 1)
            if (subtitle != null) T(subtitle, Type.Small, Tok.TextSecondary, maxLines = 1)
        }
        if (progress > 0f) ProgressFoot(progress, Modifier.align(Alignment.BottomStart))
        if (arrival != null) ArrivalOverlay(arrival.percent, width * 0.17f)
    }
}

/**
 * A page that could not load: the reason in the viewer's words, a way to ask again (the server was restarting, the
 * link came back), and the rail stays reachable.
 */
@Composable
fun ErrorPage(error: Throwable) {
    EmptyState(Icons.WifiOff, stringResource(R.string.error_title), errorText(error), Modifier.padding(start = Tok.PageStart)) {
        dev.protoflix.tv.ui.design.Button(stringResource(R.string.action_retry), icon = Icons.RotateCw, key = "error:retry", default = true) {
            dev.protoflix.tv.ui.Reload.again()
        }
    }
}

@Composable
fun PageTitle(text: String, modifier: Modifier = Modifier) {
    T(text, Type.H1, modifier = modifier.fillMaxWidth().padding(bottom = 24.dp), maxLines = 1)
}

@Composable
fun Divider(modifier: Modifier = Modifier) {
    Box(modifier.fillMaxWidth().height(1.dp).background(Tok.Border))
}

/** A panel from the right edge. */
@Composable
fun SidePanel(dim: Float = 0.5f, content: @Composable () -> Unit) {
    // A floating sheet over a dimmed screen, not a slab glued to the edge: what is behind stays, quieter. As tall as what it holds.
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = dim)), contentAlignment = Alignment.CenterEnd) {
        // Focus stays inside until the panel closes: Back is the way out, as in the web's Dialog.
        Box(
            Modifier
                .padding(top = 28.dp, bottom = 28.dp, end = 28.dp)
                .width(640.dp)
                .clip(SheetShape)
                .background(Tok.FloatBg)
                .border(1.dp, Color.White.copy(alpha = 0.09f), SheetShape)
                .focusProperties { onExit = { cancelFocusChange() } }
                .focusGroup(),
        ) {
            // Its list fades out at the foot instead of being cut by the sheet.
            Box(Modifier.fillMaxWidth().fadeEdges(bottom = 28.dp).padding(horizontal = 32.dp, vertical = 28.dp)) { content() }
        }
    }
}

private val SheetShape = androidx.compose.foundation.shape.RoundedCornerShape(28.dp)
