package dev.protoflix.tv.ui.design

import kotlinx.coroutines.delay
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.getValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Arrival
import dev.protoflix.tv.R

/*
 * A film still downloading (ADR 0048): a ring that fills with the share of the file already there, its percentage in
 * the middle. On a card it says "Downloading" under it; on the title page, also when it can be watched without waiting.
 */

/** The ring and its percentage. */
@Composable
fun ArrivalRing(percent: Int, size: Dp, modifier: Modifier = Modifier) {
    val p = percent.coerceIn(0, 100)
    Box(modifier.size(size), contentAlignment = Alignment.Center) {
        Canvas(Modifier.fillMaxSize()) {
            val w = (size / 12).toPx().coerceAtLeast(3f)
            val box = Size(this.size.width - w, this.size.height - w)
            val at = Offset(w / 2, w / 2)
            drawArc(Color.White.copy(alpha = 0.22f), 0f, 360f, false, at, box, style = Stroke(w))
            if (p > 0) drawArc(Color.White, -90f, 360f * p / 100f, false, at, box, style = Stroke(w, cap = StrokeCap.Round))
        }
        T("$p %", Type.Label.copy(fontSize = (size.value * 0.22f).sp, lineHeight = (size.value * 0.26f).sp, fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum"), Color.White, maxLines = 1)
    }
}

/** Over a card's picture: the picture darkened, the ring, and the word. */
@Composable
fun ArrivalOverlay(percent: Int, ring: Dp, modifier: Modifier = Modifier, label: Boolean = true) {
    Box(modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.58f)), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ArrivalRing(percent, ring)
            if (label) T(stringResource(R.string.arrival_card), Type.Small, Color.White, maxLines = 1)
        }
    }
}

/** On the title page: the ring, then how far and when it can be watched. */
@Composable
fun ArrivalLine(a: Arrival, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val resources = LocalResources.current
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp)) {
        // Large enough for its percentage to be read from the sofa.
        ArrivalRing(a.percent, 88.dp)
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(stringResource(R.string.arrival_line), Type.Label, Tok.Text, maxLines = 1)
            val when_ = when {
                a.paused -> resources.getString(R.string.arrival_paused)
                a.watchable_in_s == 0 -> resources.getString(R.string.arrival_now)
                a.watchable_in_s > 0 -> resources.getString(R.string.arrival_in, (a.watchable_in_s + 59) / 60)
                else -> resources.getString(R.string.arrival_unknown)
            }
            T(when_, Type.Small, Tok.TextSecondary, maxLines = 1)
        }
    }
}

/** The arrival to show for something: only while it is really arriving. */
fun arrivingOf(availability: String, arrival: Arrival?): Arrival? =
    if (availability == "arriving") arrival ?: Arrival() else null

/**
 * A card's arrival, kept current while the card shows: its title asked again every 10 s until it has arrived, then
 * null, so the ring goes (a list read once said 0 % until the page was left and opened again, 2026-11-11).
 */
@Composable
fun liveArrival(id: String, availability: String, arrival: Arrival?): Arrival? {
    val first = arrivingOf(availability, arrival)
    val api = dev.protoflix.tv.ui.LocalSession.current.api
    var now by remember(id, first) { mutableStateOf(first) }
    LaunchedEffect(id, first != null) {
        while (first != null && api != null) {
            delay(10_000)
            val d = runCatching { api.detail(id) }.getOrNull() ?: continue
            val v = d.version
            now = arrivingOf(v?.availability ?: d.availability, v?.arrival ?: d.arrival)
            if (now == null) break
        }
    }
    return now
}
