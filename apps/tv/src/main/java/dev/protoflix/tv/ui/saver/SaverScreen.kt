package dev.protoflix.tv.ui.saver

import android.graphics.Bitmap
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.ImageShader
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import dev.protoflix.core.screensaver.Backdrop
import dev.protoflix.core.screensaver.Scene
import dev.protoflix.core.screensaver.SceneCard
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.artUrl
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.surfaces.surfaceIcon
import kotlinx.coroutines.delay
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.random.Random

/*
 * The screen saver (ADR 0043). It stays on the TV day and night, so it is drawn for that: the library's backdrops,
 * darkened and vignetted, dissolving one into the next while they drift a little; the time large, the date, a clock
 * with hands; small glass bubbles from the server. Nothing stays on the same pixels: the whole drifts a few points
 * each minute and the clock changes side each hour. At night it is darker still, without grain or drift.
 */

private val Glass = RoundedCornerShape(28.dp)

/** The one chosen on this TV. */
@Composable
fun SaverScreen(scene: Scene?, modifier: Modifier = Modifier) {
    val store = LocalContext.current.app.store
    when (remember { store.saver }) {
        SaverKind.Pictures -> PicturesScreen(scene, modifier)
        SaverKind.Fireside -> HearthScreen(scene, Hearth.Plain, modifier)
        SaverKind.Christmas -> HearthScreen(scene, Hearth.Christmas, modifier)
    }
}

@Composable
private fun PicturesScreen(scene: Scene?, modifier: Modifier) {
    val now = rememberNow()
    val minute = now.hour * 60 + now.minute
    val night = scene?.settings?.night?.covers(minute) == true
    val fx = LocalEffects.current
    val moving = fx.drift && !night

    Box(modifier.fillMaxSize().background(Color.Black)) {
        Backdrops(scene?.backdrops.orEmpty(), (scene?.settings?.slide_s ?: 40).coerceAtLeast(15), moving)
        Shade(night, grain = fx.ambient && !night)

        // A few points each minute, never the same pixels for long; a side for the clock each hour.
        val dx by animateDpAsState((sin(minute / 7.0) * 18).dp, tween(6000), label = "dx")
        val dy by animateDpAsState((cos(minute / 5.0) * 12).dp, tween(6000), label = "dy")
        val flip = now.hour % 2 == 1
        Row(
            Modifier.fillMaxSize().padding(horizontal = 112.dp, vertical = 88.dp).offset(dx, dy).alpha(if (night) 0.72f else 1f),
            verticalAlignment = Alignment.Bottom,
        ) {
            val clock: @Composable () -> Unit = { ClockGroup(now, scene?.settings?.seconds != false && moving, night) }
            val bubbles: @Composable () -> Unit = { Bubbles(scene) }
            if (!flip) {
                Box(Modifier.weight(1f)) { clock() }
                bubbles()
            } else {
                bubbles()
                Box(Modifier.weight(1f), contentAlignment = Alignment.BottomEnd) { clock() }
            }
        }
    }
}

/* Time */

@Composable
internal fun rememberNow(): LocalDateTime {
    var t by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            t = System.currentTimeMillis()
            delay(1000 - t % 1000)
        }
    }
    return remember(t / 1000) { LocalDateTime.now() }
}

@Composable
private fun ClockGroup(now: LocalDateTime, sweep: Boolean, night: Boolean) {
    val locale = LocalConfiguration.current.locales[0]
    Row(verticalAlignment = Alignment.CenterVertically) {
        AnalogClock(sweep, night, Modifier.size(196.dp))
        Spacer(Modifier.width(48.dp))
        Column {
            T(
                now.format(DateTimeFormatter.ofPattern("HH:mm")),
                Type.Display.copy(fontSize = 150.sp, lineHeight = 150.sp, letterSpacing = (-4).sp, fontWeight = FontWeight.Normal, fontFeatureSettings = "tnum"),
                Color.White.copy(alpha = 0.94f),
            )
            T(
                now.format(DateTimeFormatter.ofPattern("EEEE d MMMM", locale)).replaceFirstChar { it.titlecase(locale) },
                Type.Title.copy(fontSize = 32.sp, fontWeight = FontWeight.Normal, letterSpacing = 0.5.sp),
                Color.White.copy(alpha = 0.7f),
                modifier = Modifier.padding(start = 6.dp),
            )
        }
    }
}

/** Fine hands on a hairline ring; the seconds hand glides when the effects allow it, else it steps. */
@Composable
private fun AnalogClock(sweep: Boolean, night: Boolean, modifier: Modifier) {
    var ms by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(sweep) {
        while (true) {
            if (sweep) withFrameMillis { ms = System.currentTimeMillis() }
            else { ms = System.currentTimeMillis(); delay(1000 - ms % 1000) }
        }
    }
    val accent = if (night) Color(0xFF9A4A55) else Tok.Accent
    Canvas(modifier) {
        val r = size.minDimension / 2
        val c = center
        drawCircle(Color.White.copy(alpha = 0.06f), r)
        drawCircle(Color.White.copy(alpha = 0.28f), r, style = Stroke(1.5.dp.toPx()))
        for (i in 0 until 12) {
            val a = i * PI / 6
            val outer = r - 10.dp.toPx()
            val inner = outer - (if (i % 3 == 0) 16.dp else 8.dp).toPx()
            drawLine(
                Color.White.copy(alpha = if (i % 3 == 0) 0.85f else 0.45f),
                Offset(c.x + (sin(a) * inner).toFloat(), c.y - (cos(a) * inner).toFloat()),
                Offset(c.x + (sin(a) * outer).toFloat(), c.y - (cos(a) * outer).toFloat()),
                strokeWidth = (if (i % 3 == 0) 3 else 2).dp.toPx(), cap = StrokeCap.Round,
            )
        }
        val local = LocalDateTime.now()
        val sec = local.second + (ms % 1000) / 1000.0
        val min = local.minute + sec / 60
        val hour = local.hour % 12 + min / 60
        fun hand(turn: Double, length: Float, width: Float, color: Color, tail: Float = 0f) {
            val a = turn * 2 * PI
            val dx = sin(a).toFloat()
            val dy = -cos(a).toFloat()
            drawLine(color, Offset(c.x - dx * tail, c.y - dy * tail), Offset(c.x + dx * length, c.y + dy * length), width, StrokeCap.Round)
        }
        hand(hour / 12, r * 0.5f, 6.dp.toPx(), Color.White.copy(alpha = 0.95f))
        hand(min / 60, r * 0.76f, 4.dp.toPx(), Color.White.copy(alpha = 0.95f))
        hand(sec / 60, r * 0.84f, 1.6.dp.toPx(), accent, tail = r * 0.18f)
        drawCircle(accent, 5.dp.toPx(), c)
        drawCircle(Color.Black, 2.dp.toPx(), c)
    }
}

/* Background */

/** Each backdrop for slide_s, then a long dissolve to the next; while it stays, a slow push in from a side of its own. */
@Composable
private fun Backdrops(list: List<Backdrop>, slideS: Int, moving: Boolean) {
    if (list.isEmpty()) return
    var index by remember { mutableIntStateOf(0) }
    val context = LocalContext.current
    val base = LocalServerBase.current
    val width = if (context.resources.displayMetrics.widthPixels >= 3000) 2880 else 1440
    fun url(b: Backdrop) = if (b.source == "library") artUrl(base, b.url, width) else artUrl(base, b.url, 0)
    LaunchedEffect(list, slideS) {
        while (true) {
            // The next one is fetched while this one shows: the dissolve never waits for the network.
            val next = list[(index + 1) % list.size]
            url(next)?.let { coil3.SingletonImageLoader.get(context).enqueue(ImageRequest.Builder(context).data(it).build()) }
            delay(slideS * 1000L)
            index = (index + 1) % list.size
        }
    }
    Crossfade(index, animationSpec = tween(3200, easing = LinearEasing), label = "backdrop") { i ->
        val b = list[i % list.size]
        val push = remember(i) { Animatable(0f) }
        val dir = remember(i) { Random(b.url.hashCode()).let { Offset(it.nextFloat() * 2 - 1, it.nextFloat() * 2 - 1) } }
        if (moving) LaunchedEffect(i) { push.animateTo(1f, tween((slideS + 4) * 1000, easing = LinearEasing)) }
        AsyncImage(
            ImageRequest.Builder(context).data(url(b)).build(), null,
            Modifier.fillMaxSize().graphicsLayer {
                val p = push.value
                val s = 1.06f - 0.06f * p
                scaleX = s; scaleY = s
                translationX = dir.x * size.width * 0.018f * (p - 0.5f)
                translationY = dir.y * size.height * 0.018f * (p - 0.5f)
            },
            contentScale = ContentScale.Crop,
            // A little less colour: the room's light, not the poster's.
            colorFilter = Muted,
        )
    }
}

private val Muted = androidx.compose.ui.graphics.ColorFilter.colorMatrix(androidx.compose.ui.graphics.ColorMatrix().apply { setToSaturation(0.72f) })

/** Dark enough to read and to rest the panel; the edges darker still; a film grain so the black never bands. */
@Composable
private fun Shade(night: Boolean, grain: Boolean) {
    val noise = remember { grainTile() }
    Canvas(Modifier.fillMaxSize()) {
        drawRect(Color.Black.copy(alpha = if (night) 0.82f else 0.66f))
        drawRect(
            Brush.radialGradient(
                0f to Color.Transparent, 0.45f to Color.Black.copy(alpha = 0.18f), 1f to Color.Black.copy(alpha = 0.92f),
                center = Offset(size.width * 0.5f, size.height * 0.42f), radius = size.maxDimension * 0.72f,
            ),
        )
        drawRect(Brush.verticalGradient(0.55f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.55f)))
        if (grain) drawRect(ShaderBrush(ImageShader(noise, TileMode.Repeated, TileMode.Repeated)), alpha = 0.05f)
    }
}

private fun grainTile(): ImageBitmap {
    val n = 160
    val rnd = Random(7)
    val px = IntArray(n * n) { val v = rnd.nextInt(256); (0xFF shl 24) or (v shl 16) or (v shl 8) or v }
    return Bitmap.createBitmap(px, n, n, Bitmap.Config.ARGB_8888).asImageBitmap()
}

/* Bubbles */

@Composable
private fun Bubbles(scene: Scene?) {
    val cards = remember(scene) { scene?.cards().orEmpty() }
    val music = MusicPlayback.controller?.current
    Column(Modifier.width(460.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        if (music != null) MusicBubble()
        cards.take(if (music != null) 2 else 3).forEach { card ->
            when (card) {
                is SceneCard.Weather -> WeatherBubble(card)
                is SceneCard.Entities -> EntitiesBubble(card)
                is SceneCard.Tasks -> TasksBubble(card)
                is SceneCard.Tonight -> TonightBubble(card)
            }
        }
    }
}

@Composable
private fun GlassBubble(content: @Composable () -> Unit) {
    Box(
        Modifier.fillMaxWidth().clip(Glass)
            .background(Brush.verticalGradient(listOf(Color.White.copy(alpha = 0.10f), Color.White.copy(alpha = 0.05f))))
            .border(1.dp, Color.White.copy(alpha = 0.12f), Glass)
            .padding(horizontal = 28.dp, vertical = 22.dp),
    ) { content() }
}

private val Soft = Color.White.copy(alpha = 0.62f)

@Composable
private fun WeatherBubble(w: SceneCard.Weather) {
    GlassBubble {
        Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(weatherIcon(w.now.code, w.now.is_day), 56.dp, Color.White.copy(alpha = 0.92f))
                Spacer(Modifier.width(18.dp))
                T("${w.now.temp_c.roundToInt()}°", Type.H1.copy(fontSize = 56.sp, lineHeight = 60.sp, fontWeight = FontWeight.Normal), Color.White)
                Spacer(Modifier.width(18.dp))
                Column(Modifier.weight(1f)) {
                    T(w.place, Type.Label, Color.White.copy(alpha = 0.9f), maxLines = 1)
                    w.today?.let { d ->
                        val range = listOfNotNull(d.min_c?.let { "${it.roundToInt()}°" }, d.max_c?.let { "${it.roundToInt()}°" }).joinToString(" / ")
                        if (range.isNotEmpty()) T(range, Type.Small, Soft, maxLines = 1)
                    }
                }
            }
            if (w.hours.isNotEmpty()) Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                w.hours.take(4).forEach { h ->
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        T(h.at, Type.Small.copy(fontSize = 19.sp), Soft)
                        Icon(weatherIcon(h.code, daylight(h.at, w.today)), 26.dp, Color.White.copy(alpha = 0.8f), Modifier.padding(vertical = 4.dp))
                        T("${h.temp_c.roundToInt()}°", Type.Small, Color.White.copy(alpha = 0.85f))
                    }
                }
            }
        }
    }
}

/** Whether an hour of the forecast is between sunrise and sunset; 7 to 20 without them. */
private fun daylight(at: String, today: SceneCard.Today?): Boolean {
    fun m(s: String?) = s?.split(':')?.takeIf { it.size == 2 }?.let { (h, mm) -> (h.toIntOrNull() ?: return null) * 60 + (mm.toIntOrNull() ?: return null) }
    val t = m(at) ?: return true
    return t in (m(today?.sunrise) ?: 420) until (m(today?.sunset) ?: 1200)
}

/** WMO codes as Open-Meteo gives them. */
private fun weatherIcon(code: Int, day: Boolean) = when (code) {
    0 -> if (day) Icons.Sun else Icons.Moon
    1, 2 -> if (day) Icons.CloudSun else Icons.Moon
    3 -> Icons.Cloud
    45, 48 -> Icons.CloudFog
    in 51..67, in 80..82 -> Icons.CloudRain
    in 71..77, 85, 86 -> Icons.CloudSnow
    in 95..99 -> Icons.CloudLightning
    else -> Icons.Cloud
}

@Composable
private fun EntitiesBubble(e: SceneCard.Entities) {
    GlassBubble {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            e.title?.let { T(it, Type.Small.copy(letterSpacing = 1.5.sp), Soft) }
            e.items.take(4).forEach { item ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    item.icon?.let { Icon(surfaceIcon(it), 24.dp, Soft); Spacer(Modifier.width(14.dp)) }
                    T(item.label, Type.Label, Color.White.copy(alpha = 0.8f), Modifier.weight(1f), maxLines = 1)
                    T(item.value, Type.Label, toneColor(item.tone), maxLines = 1)
                }
            }
        }
    }
}

private fun toneColor(tone: String?) = when (tone) {
    "good" -> Color(0xFF7FD6A4)
    "warning" -> Color(0xFFF2C46B)
    "danger" -> Color(0xFFF08A8A)
    else -> Color.White
}

@Composable
private fun TasksBubble(t: SceneCard.Tasks) {
    GlassBubble {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            T(t.title, Type.Small.copy(letterSpacing = 1.5.sp), Soft)
            t.items.take(4).forEach { task ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(
                        Modifier.size(22.dp).clip(RoundedCornerShape(11.dp))
                            .border(2.dp, Color.White.copy(alpha = if (task.done) 0.3f else 0.7f), RoundedCornerShape(11.dp)),
                        contentAlignment = Alignment.Center,
                    ) { if (task.done) Icon(Icons.Check, 14.dp, Color.White.copy(alpha = 0.4f)) }
                    Spacer(Modifier.width(14.dp))
                    T(task.text, Type.Label, Color.White.copy(alpha = if (task.done) 0.4f else 0.9f), maxLines = 1)
                }
            }
            if (t.more > 0) T(stringResource(R.string.saver_more, t.more), Type.Small, Soft)
        }
    }
}

@Composable
private fun TonightBubble(t: SceneCard.Tonight) {
    val next = t.next ?: t.new.firstOrNull() ?: return
    GlassBubble {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            T(stringResource(if (t.next != null) R.string.saver_tonight else R.string.saver_new), Type.Small.copy(letterSpacing = 1.5.sp), Soft)
            T(next.title, Type.Title, Color.White, maxLines = 1)
            next.subtitle?.let { T(it, Type.Small, Soft, maxLines = 1) }
        }
    }
}

/** The music that plays behind: its cover, what it is, how far it is. */
@Composable
private fun MusicBubble() {
    val c = MusicPlayback.controller ?: return
    val track = c.current ?: return
    val album = MusicPlayback.album
    var position by remember { mutableLongStateOf(c.position) }
    LaunchedEffect(c) { while (true) { position = c.player.currentPosition; delay(1000) } }
    GlassBubble {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(96.dp).clip(RoundedCornerShape(16.dp))) {
                Artwork(album?.cover_url, album?.id ?: track.id, ArtWidth.Small, Modifier.fillMaxSize())
            }
            Spacer(Modifier.width(22.dp))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                T(stringResource(if (c.playing) R.string.saver_playing else R.string.saver_paused), Type.Small.copy(letterSpacing = 1.5.sp), Soft)
                T(track.title, Type.Title, Color.White, maxLines = 1)
                T(track.artist.ifBlank { album?.artist?.name.orEmpty() }, Type.Small, Soft, maxLines = 1)
                val total = c.duration
                if (total > 0) Box(Modifier.padding(top = 8.dp).fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)).background(Color.White.copy(alpha = 0.15f))) {
                    Box(Modifier.fillMaxHeight().fillMaxWidth((position.toFloat() / total).coerceIn(0f, 1f)).background(Color.White.copy(alpha = 0.85f)))
                }
            }
        }
    }
}
