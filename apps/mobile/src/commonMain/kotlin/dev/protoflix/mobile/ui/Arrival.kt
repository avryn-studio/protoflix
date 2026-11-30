package dev.protoflix.mobile.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Arrival
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.arrival_card
import dev.protoflix.mobile.res.arrival_in
import dev.protoflix.mobile.res.arrival_now
import dev.protoflix.mobile.res.arrival_paused
import dev.protoflix.mobile.res.arrival_unknown
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource

/*
 * A film still downloading (ADR 0048), as the TV shows it (apps/tv/.../design/Arrival.kt): a ring that fills with the
 * share of the file already there, its percentage in the middle. It can be watched meanwhile. Its percentage comes in
 * by itself while it is shown: asked again every 5 s, until it has arrived.
 */

/** How often a title on screen that is still arriving is asked again. */
const val ARRIVAL_REFRESH_MS = 5_000L

/** The arrival to show for something: only while it is really arriving. */
fun arrivingOf(availability: String, arrival: Arrival?): Arrival? =
    if (availability == "arriving") arrival ?: Arrival() else null

/** Something that can be played: there, or arriving (ADR 0048: what has arrived plays, the rest follows). */
fun playable(availability: String): Boolean = availability == "available" || availability == "arriving"

/**
 * The arrival of [itemId] as it moves: [initial] at first, then the server's every 5 s while it still arrives; null
 * once it has arrived.
 */
@Composable
fun rememberArrival(itemId: String, availability: String, initial: Arrival?): Arrival? {
    val api = LocalSession.current.api
    var now by remember(itemId) { mutableStateOf(arrivingOf(availability, initial)) }
    LaunchedEffect(itemId, availability) {
        now = arrivingOf(availability, initial)
        while (now != null && api != null) {
            delay(ARRIVAL_REFRESH_MS)
            val d = runCatching { api.detail(itemId) }.getOrNull() ?: continue
            val v = d.version
            now = arrivingOf(v?.availability ?: d.availability, v?.arrival ?: d.arrival)
                ?: arrivingOf(d.availability, d.arrival)
        }
    }
    return now
}

/** The ring and its percentage; the arc moves to each new share instead of jumping. */
@Composable
fun ArrivalRing(percent: Int, size: Dp, modifier: Modifier = Modifier) {
    val p = percent.coerceIn(0, 100)
    val shown by animateFloatAsState(p / 100f, tween(Motion.Slow, easing = Motion.Cine), label = "arrival")
    Box(modifier.size(size), contentAlignment = Alignment.Center) {
        Canvas(Modifier.fillMaxSize()) {
            val w = (size / 12).toPx().coerceAtLeast(3f)
            val box = Size(this.size.width - w, this.size.height - w)
            val at = Offset(w / 2, w / 2)
            drawArc(Color.White.copy(alpha = 0.22f), 0f, 360f, false, at, box, style = Stroke(w))
            if (shown > 0f) drawArc(Color.White, -90f, 360f * shown, false, at, box, style = Stroke(w, cap = StrokeCap.Round))
        }
        T(
            "$p %",
            Type.Label.copy(fontSize = (size.value * 0.24f).sp, lineHeight = (size.value * 0.28f).sp, fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum"),
            Color.White, maxLines = 1,
        )
    }
}

/** Over a card's picture: the picture darkened, the ring, and "En téléchargement" under it. */
@Composable
fun ArrivalOverlay(percent: Int, ring: Dp, modifier: Modifier = Modifier, label: Boolean = true) {
    Box(modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.58f)), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            ArrivalRing(percent, ring)
            if (label) T(stringResource(Res.string.arrival_card), Type.Caption.copy(fontWeight = FontWeight.SemiBold), Color.White, maxLines = 1)
        }
    }
}

/** On the title page: the ring, then how far and when it can be watched without waiting. */
@Composable
fun ArrivalLine(a: Arrival, modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        ArrivalRing(a.percent, 56.dp)
        Column {
            T(stringResource(Res.string.arrival_card), Type.Label.copy(fontWeight = FontWeight.SemiBold), Tok.Text, maxLines = 1)
            val line = when {
                a.paused -> stringResource(Res.string.arrival_paused)
                a.watchable_in_s == 0 -> stringResource(Res.string.arrival_now)
                a.watchable_in_s > 0 -> stringResource(Res.string.arrival_in, (a.watchable_in_s + 59) / 60)
                else -> stringResource(Res.string.arrival_unknown)
            }
            T(line, Type.Small, Tok.TextSecondary, maxLines = 2)
        }
    }
}
