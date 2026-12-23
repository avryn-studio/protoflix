package dev.protoflix.tv.ui.design

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import android.view.KeyEvent as NativeKey
import androidx.compose.ui.layout.layout
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/*
 * Focus is the app's only cursor. Three promises:
 * - it is always visible: a white ring, never colour alone;
 * - it comes back: returning to a page puts it where it was (FocusMemory);
 * - it costs one layer: the scale runs in graphicsLayer and never recomposes the card.
 */

/** Where focus stood on a page. Each back-stack entry owns one. */
class FocusMemory {
    var key: String? = null
    var pending = true
    val requesters = HashMap<String, FocusRequester>()

    /** Puts focus back where it stood on this page (from the rail, for instance). */
    fun restore(): Boolean {
        val target = key?.let { requesters[it] } ?: requesters.values.firstOrNull() ?: return false
        return runCatching { target.requestFocus() }.isSuccess
    }
}

val LocalFocusMemory = staticCompositionLocalOf { FocusMemory() }

/** Makes this element a place focus can come back to, or the page's first focus when [default]. */
@Composable
fun Modifier.focusKey(key: String, default: Boolean = false): Modifier {
    val memory = LocalFocusMemory.current
    val requester = remember { FocusRequester() }
    DisposableEffect(key) {
        memory.requesters[key] = requester
        onDispose { if (memory.requesters[key] === requester) memory.requesters.remove(key) }
    }
    LaunchedEffect(key) {
        if (memory.pending && (memory.key == key || (memory.key == null && default))) {
            memory.pending = false
            withFrameNanos { }
            runCatching { requester.requestFocus() }
        }
    }
    return this
        .focusRequester(requester)
        .onFocusChanged { if (it.isFocused) memory.key = key }
}

/** The ring drawn around a focused element: a gap in the page's ground, then the white mark. */
fun Modifier.focusRing(focused: () -> Boolean, radius: Dp, ring: Color = Tok.Text, gap: Color = Color.Black.copy(alpha = 0.55f)): Modifier =
    drawWithContent {
        drawContent()
        if (focused()) {
            val g = Tok.RingGap.toPx()
            val w = Tok.RingWidth.toPx()
            val r = radius.toPx()
            drawRoundRect(
                color = gap,
                topLeft = Offset(-g / 2, -g / 2),
                size = Size(size.width + g, size.height + g),
                cornerRadius = CornerRadius(r + g / 2),
                style = Stroke(g),
            )
            drawRoundRect(
                color = ring,
                topLeft = Offset(-g - w / 2, -g - w / 2),
                size = Size(size.width + 2 * g + w, size.height + 2 * g + w),
                cornerRadius = CornerRadius(r + g + w / 2),
                style = Stroke(w),
            )
        }
    }

/**
 * Lifts a row or a card holding the focus above the ones drawn after it: the ring of a key or a card that is not the
 * container's direct child is then not covered by the next row.
 */
@Composable
fun Modifier.liftFocus(): Modifier {
    var inside by remember { mutableStateOf(false) }
    return this.zIndex(if (inside) 1f else 0f).onFocusChanged { inside = it.hasFocus }
}

/**
 * A focusable, pressable element at TV scale: ring, optional growth, remembered focus.
 * Modifier order matters: the ring sits outside the element's own clip.
 */
@Composable
fun Modifier.tvPress(
    key: String? = null,
    default: Boolean = false,
    radius: Dp = 12.dp,
    grow: Float = 1.04f,
    enabled: Boolean = true,
    onFocus: (() -> Unit)? = null,
    /** OK held: more to do with this element. */
    onHold: (() -> Unit)? = null,
    /** The remote's play key on this element, while nothing plays (a song that plays takes it for itself). */
    onPlay: (() -> Unit)? = null,
    onClick: () -> Unit,
): Modifier {
    val fx = LocalEffects.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val scale by animateFloatAsState(
        targetValue = if (focused && fx.focusMotion) grow else 1f,
        animationSpec = tween(fx.dur(Tok.Dur), easing = Tok.EaseCine),
        label = "focus",
    )
    LaunchedEffect(focused) { if (focused) onFocus?.invoke() }
    val keyed = if (key != null) focusKey(key, default) else this
    return keyed
        // Above its neighbours while focused: the ring, drawn outside, is not covered by the next one.
        .zIndex(if (focused) 1f else 0f)
        .graphicsLayer { scaleX = scale; scaleY = scale }
        .focusRing({ focused }, radius)
        .then(if (enabled && (onHold != null || onPlay != null)) Modifier.heldKeys(onHold, onPlay, onClick) else Modifier)
        .clickable(interactionSource = interaction, indication = null, enabled = enabled, onClick = onClick)
}

/** How many repeats of a key held down make a long press: about half a second on a remote. */
private const val HOLD_REPEATS = 1

/** OK told apart from OK held: the short press acts when the key comes up, the long one while it is still down. */
@Composable
private fun Modifier.heldKeys(onHold: (() -> Unit)?, onPlay: (() -> Unit)?, onClick: () -> Unit): Modifier {
    // 0: up, 1: down, 2: held and done.
    val press = remember { intArrayOf(0) }
    return onFocusChanged { if (!it.hasFocus) press[0] = 0 }.onPreviewKeyEvent { e ->
        val k = e.nativeKeyEvent
        when (k.keyCode) {
            NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_NUMPAD_ENTER -> {
                if (onHold == null) return@onPreviewKeyEvent false
                if (e.type == KeyEventType.KeyDown) {
                    if (k.repeatCount == 0) press[0] = 1
                    else if (press[0] == 1 && k.repeatCount >= HOLD_REPEATS) { press[0] = 2; onHold() }
                } else if (press[0] != 0) {
                    val short = press[0] == 1
                    press[0] = 0
                    if (short) onClick()
                }
                true
            }
            // The menu key some remotes have, and OK held on the phone's remote.
            NativeKey.KEYCODE_MENU -> {
                if (onHold == null) return@onPreviewKeyEvent false
                if (e.type == KeyEventType.KeyDown && k.repeatCount == 0) onHold()
                true
            }
            NativeKey.KEYCODE_MEDIA_PLAY, NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> {
                if (onPlay == null) return@onPreviewKeyEvent false
                if (e.type == KeyEventType.KeyDown && k.repeatCount == 0) onPlay()
                true
            }
            else -> false
        }
    }
}

/**
 * Widens a row past its page's margins, so its cards run to the screen's edge instead of being cut short of it; its
 * content padding keeps the first and last cards within the margins.
 */
fun Modifier.bleed(start: Dp = 0.dp, end: Dp = 0.dp): Modifier = layout { m, c ->
    val s = start.roundToPx()
    val e = end.roundToPx()
    val w = if (c.hasBoundedWidth) c.maxWidth + s + e else c.maxWidth
    val p = m.measure(c.copy(minWidth = w, maxWidth = w))
    layout(c.maxWidth, p.height) { p.place(-s, 0) }
}

/**
 * Fades a scrolling list into the page at its edges instead of cutting it on a line: [top] once it has scrolled
 * ([showTop]), [end] while more follows ([showEnd]). Inside the list, so the rings of its edge items stay whole.
 */
fun Modifier.fadeEdges(top: Dp = 0.dp, end: Dp = 0.dp, showTop: () -> Boolean = { true }, showEnd: () -> Boolean = { true }, bottom: Dp = 0.dp): Modifier =
    // The layer the fade needs only while there is something to fade: none at rest.
    graphicsLayer {
        val fading = (top > 0.dp && showTop()) || (end > 0.dp && showEnd()) || bottom > 0.dp
        compositingStrategy = if (fading) androidx.compose.ui.graphics.CompositingStrategy.Offscreen else androidx.compose.ui.graphics.CompositingStrategy.Auto
    }
        .drawWithContent {
            drawContent()
            if (top > 0.dp && showTop()) {
                val h = top.toPx()
                drawRect(
                    androidx.compose.ui.graphics.Brush.verticalGradient(0f to Color.Transparent, 1f to Color.Black, startY = 0f, endY = h),
                    size = Size(size.width, h), blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                )
            }
            if (bottom > 0.dp) {
                val h = bottom.toPx()
                drawRect(
                    androidx.compose.ui.graphics.Brush.verticalGradient(0f to Color.Black, 1f to Color.Transparent, startY = size.height - h, endY = size.height),
                    topLeft = Offset(0f, size.height - h), size = Size(size.width, h), blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                )
            }
            if (end > 0.dp && showEnd()) {
                val w = end.toPx()
                drawRect(
                    androidx.compose.ui.graphics.Brush.horizontalGradient(0f to Color.Black, 1f to Color.Transparent, startX = size.width - w, endX = size.width),
                    topLeft = Offset(size.width - w, 0f), size = Size(w, size.height), blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                )
            }
        }

/**
 * Hides what runs under the rail: nothing drawn left of [clear], then a ramp over [fade]. The strips that keep a frame
 * ready on each side for their slide would otherwise show a cut picture behind the rail's icons. The layer it needs
 * exists only while [active] says something is there. [origin] is where the screen's left edge falls in this modifier: a strip
 * made wider than the screen starts that far to its left.
 */
fun Modifier.fadeStart(clear: Dp, fade: Dp, origin: Dp = 0.dp, active: () -> Boolean = { true }): Modifier =
    graphicsLayer {
        compositingStrategy = if (active()) androidx.compose.ui.graphics.CompositingStrategy.Offscreen else androidx.compose.ui.graphics.CompositingStrategy.Auto
    }
        .drawWithContent {
            drawContent()
            if (active()) {
                val c = (origin + clear).toPx()
                val f = fade.toPx()
                // Clear, not a transparent DstIn: a draw with no alpha is skipped by the renderer, and nothing would be hidden.
                drawRect(Color.Black, size = Size(c, size.height), blendMode = androidx.compose.ui.graphics.BlendMode.Clear)
                drawRect(
                    androidx.compose.ui.graphics.Brush.horizontalGradient(0f to Color.Transparent, 1f to Color.Black, startX = c, endX = c + f),
                    topLeft = Offset(c, 0f), size = Size(f, size.height), blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                )
            }
        }
