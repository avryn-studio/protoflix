package dev.protoflix.mobile.books

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PagerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.reader_broken_pdf
import dev.protoflix.mobile.res.reader_page
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.Spinner
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource
import kotlin.math.max

private const val CLOSEST = 5f

/** Light on dark: every colour turned over. */
private val Inverted = ColorFilter.colorMatrix(
    ColorMatrix(floatArrayOf(-0.92f, 0f, 0f, 0f, 235f, 0f, -0.92f, 0f, 0f, 235f, 0f, 0f, -0.92f, 0f, 235f, 0f, 0f, 0f, 1f, 0f)),
)

/** The pages of a PDF, one at a time; two fingers or two touches bring one closer. */
@Composable
internal fun PdfView(file: PdfFile, pager: PagerState, ink: Ink, inverted: Boolean, oneHand: Boolean, onTap: () -> Unit, onEnd: () -> Unit) {
    val scope = rememberCoroutineScope()
    var close by remember { mutableStateOf(false) }
    fun turn(by: Int) {
        val to = pager.currentPage + by
        if (to >= pager.pageCount) onEnd()
        else if (to >= 0) scope.launch { pager.animateScrollToPage(to, animationSpec = tween(360, easing = Motion.Out)) }
    }
    HorizontalPager(pager, Modifier.fillMaxSize(), beyondViewportPageCount = 1, userScrollEnabled = !close) { n ->
        Page(file, n, pager.currentPage == n, ink, inverted, { if (pager.currentPage == n) close = it }) { share ->
            when {
                share > 0.7f -> turn(1)
                share < 0.3f -> turn(if (oneHand) 1 else -1)
                else -> onTap()
            }
        }
    }
}

@Composable
private fun Page(file: PdfFile, n: Int, current: Boolean, ink: Ink, inverted: Boolean, onClose: (Boolean) -> Unit, onTap: (Float) -> Unit) {
    val scope = rememberCoroutineScope()
    var scale by remember { mutableFloatStateOf(1f) }
    var at by remember { mutableStateOf(Offset.Zero) }
    val glide = remember { Animatable(0f) }
    val tapped by rememberUpdatedState(onTap)
    LaunchedEffect(current) { if (!current) { scale = 1f; at = Offset.Zero } }
    LaunchedEffect(scale > 1.01f, current) { if (current) onClose(scale > 1.01f) }
    BoxWithConstraints(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        val (w, h) = with(LocalDensity.current) { maxWidth.roundToPx() to maxHeight.roundToPx() }
        var picture by remember(file, n) { mutableStateOf<ImageBitmap?>(null) }
        var broken by remember(file, n) { mutableStateOf(false) }
        // Closer, the page is drawn again with the detail it now needs, once the fingers rest.
        val sharp = if (scale > 2.2f) 3 else if (scale > 1.2f) 2 else 1
        LaunchedEffect(file, n, w, h, sharp) {
            if (w == 0 || h == 0) return@LaunchedEffect
            if (sharp > 1) delay(180)
            val drawn = file.draw(n, w * sharp, h * sharp)
            if (drawn != null) picture = drawn else if (picture == null) broken = true
        }
        fun hold(s: Float, o: Offset): Offset = Offset(o.x.coerceIn(-w * (s - 1) / 2, w * (s - 1) / 2), o.y.coerceIn(-h * (s - 1) / 2, h * (s - 1) / 2))
        fun zoom(to: Float, around: Offset) {
            val c = around - Offset(w / 2f, h / 2f)
            at = hold(to, c - (c - at) * (to / scale))
            scale = to
        }
        Box(
            Modifier.fillMaxSize().pointerInput(w, h) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    var gone = Offset.Zero
                    var moving = false
                    do {
                        val e = awaitPointerEvent()
                        val two = e.changes.count { it.pressed } > 1
                        val pan = e.calculatePan()
                        gone += pan
                        if (two || (scale > 1f && gone.getDistance() > viewConfiguration.touchSlop)) moving = true
                        if (moving && (two || scale > 1f)) {
                            val z = e.calculateZoom()
                            if (z != 1f) zoom((scale * z).coerceIn(1f, CLOSEST), e.calculateCentroid())
                            at = hold(scale, at + pan)
                            e.changes.forEach { if (it.positionChanged()) it.consume() }
                        }
                    } while (e.changes.any { it.pressed })
                }
            }.pointerInput(w, h) {
                detectTapGestures(
                    onDoubleTap = { p ->
                        scope.launch {
                            val from = scale
                            val to = if (from > 1.05f) 1f else 2.4f
                            glide.snapTo(0f)
                            glide.animateTo(1f, tween(320, easing = Motion.Out)) { zoom(from + (to - from) * value, p) }
                        }
                    },
                    onTap = { tapped(it.x / max(1, w)) },
                )
            },
            contentAlignment = Alignment.Center,
        ) {
            if (broken) Centered(stringResource(Res.string.reader_broken_pdf), ink.dim)
            Crossfade(picture == null, animationSpec = tween(Motion.Fast), label = "page") { waiting ->
                val p = picture
                if (waiting || p == null) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { if (!broken) Spinner(color = ink.dim) }
                else Image(
                    p, stringResource(Res.string.reader_page, n + 1),
                    Modifier.fillMaxSize().graphicsLayer { scaleX = scale; scaleY = scale; translationX = at.x; translationY = at.y },
                    contentScale = ContentScale.Fit, colorFilter = if (inverted) Inverted else null,
                )
            }
        }
    }
}
