package dev.protoflix.tv.ui.design

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
fun T(
    text: String,
    style: TextStyle = Type.Body,
    color: Color = style.color,
    modifier: Modifier = Modifier,
    maxLines: Int = Int.MAX_VALUE,
) {
    BasicText(text, modifier, style.copy(color = color), overflow = TextOverflow.Ellipsis, maxLines = maxLines)
}

@Composable
fun Icon(vector: ImageVector, size: Dp = 28.dp, tint: Color = Tok.Text, modifier: Modifier = Modifier) {
    Image(rememberVectorPainter(vector), null, modifier.size(size), colorFilter = ColorFilter.tint(tint))
}

/* The two icons the web draws filled. */
private fun solid(path: String) = ImageVector.Builder(defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
    .addPath(addPathNodes(path), fill = SolidColor(Color.White)).build()

object SolidIcons {
    val Play by lazy { solid("M6 4.3v15.4a1 1 0 0 0 1.53.85l12.3-7.7a1 1 0 0 0 0-1.7L7.53 3.45A1 1 0 0 0 6 4.3z") }
    val Pause by lazy { solid("M7 4h3a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1zm7 0h3a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-3a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z") }
}

/** [Glass]: over a film, as the web's moment buttons (skip the intro, start over): dark, a fine light ring. */
enum class ButtonKind { Primary, Secondary, Contrast, Ghost, Glass }

@Composable
fun Button(
    label: String,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    kind: ButtonKind = ButtonKind.Secondary,
    key: String? = null,
    default: Boolean = false,
    onFocus: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    val tone = LocalTone.current
    val (bg, fg) = when (kind) {
        ButtonKind.Primary -> tone.fill to Color.White
        ButtonKind.Secondary -> Color.White.copy(alpha = 0.14f) to Tok.Text
        ButtonKind.Contrast -> Tok.Text to Tok.OnContrast
        ButtonKind.Ghost -> Color.Transparent to Tok.TextSecondary
        ButtonKind.Glass -> Color(0xD1121214) to Tok.Text
    }
    Row(
        modifier
            .tvPress(key, default, radius = 32.dp, grow = 1.05f, onFocus = onFocus, onClick = onClick)
            .clip(Tok.RPill)
            .background(bg)
            .then(if (kind == ButtonKind.Glass) Modifier.border(1.dp, Color.White.copy(alpha = 0.22f), Tok.RPill) else Modifier)
            .height(64.dp)
            .padding(start = if (icon != null) 26.dp else 34.dp, end = 34.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (icon != null) Icon(icon, 28.dp, fg)
        T(label, Type.Label.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), fg, maxLines = 1)
    }
}

@Composable
fun IconButton(
    icon: ImageVector,
    modifier: Modifier = Modifier,
    size: Dp = 64.dp,
    key: String? = null,
    default: Boolean = false,
    on: Boolean = false,
    onFocus: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    Box(
        modifier
            .tvPress(key, default, radius = size / 2, grow = 1.08f, onFocus = onFocus, onClick = onClick)
            .clip(CircleShape)
            .background(if (on) Color.White.copy(alpha = 0.28f) else Color.White.copy(alpha = 0.14f))
            .size(size),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, size * 0.44f, Tok.Text) }
}

/** A technical badge, as on the web: gold for 4K, a hairline for the rest. Only what the file really has. */
@Composable
fun TechBadge(value: String) {
    val gold = value == "2160p"
    Box(
        Modifier
            .clip(Tok.RSm)
            .background(if (gold) Tok.Gold.copy(alpha = 0.16f) else Color.Black.copy(alpha = 0.25f))
            .border(1.5.dp, if (gold) Tok.Gold.copy(alpha = 0.55f) else Color.White.copy(alpha = 0.25f), Tok.RSm)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) { T(badgeLabel(value), Type.Badge, if (gold) Tok.Gold else Tok.Text, maxLines = 1) }
}

private fun badgeLabel(v: String) = when (v) {
    "2160p" -> "4K UHD"
    "hdr10" -> "HDR10"
    "hlg" -> "HLG"
    "dolby_vision" -> "Dolby Vision"
    "dolby_atmos" -> "Dolby Atmos"
    else -> v
}

@Composable
fun BadgeRow(badges: List<String>, modifier: Modifier = Modifier) {
    if (badges.isEmpty()) return
    // A file labelled 2160p needs no 1080p, and order follows the web's (definition, range, sound).
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        for (b in badges.take(5)) TechBadge(b)
    }
}

/** Year · genres · extent: only what is known. */
@Composable
fun MetaLine(parts: List<String>, modifier: Modifier = Modifier, style: TextStyle = Type.Meta) {
    T(parts.filter { it.isNotBlank() }.joinToString("  ·  "), style, modifier = modifier, maxLines = 1)
}

/** The progress along a card's foot. */
@Composable
fun ProgressFoot(progress: Float, modifier: Modifier = Modifier) {
    val tone = LocalTone.current
    Box(modifier.fillMaxWidth().height(6.dp).background(Color.White.copy(alpha = 0.22f))) {
        Box(Modifier.fillMaxWidth(progress.coerceIn(0f, 1f)).height(6.dp).background(tone.mark))
    }
}

@Composable
fun Switch(on: Boolean, modifier: Modifier = Modifier) {
    val tone = LocalTone.current
    Box(
        modifier
            .size(width = 64.dp, height = 36.dp)
            .clip(Tok.RPill)
            .background(if (on) tone.mark else Color.White.copy(alpha = 0.18f)),
    ) {
        Box(
            Modifier
                .offset(x = if (on) 32.dp else 4.dp, y = 4.dp)
                .size(28.dp)
                .clip(CircleShape)
                .background(if (on) Tok.Bg else Tok.TextSecondary),
        )
    }
}

/** A line of a settings list: label, explanation, and what it holds at the end. */
@Composable
fun SettingRow(
    label: String,
    modifier: Modifier = Modifier,
    detail: String? = null,
    key: String? = null,
    default: Boolean = false,
    enabled: Boolean = true,
    trailing: @Composable () -> Unit = {},
    onClick: () -> Unit,
) {
    val interaction = androidx.compose.runtime.remember { MutableInteractionSource() }
    Row(
        modifier
            .fillMaxWidth()
            .tvPress(key, default, radius = 14.dp, grow = 1.01f, enabled = enabled, onClick = onClick)
            .clip(Tok.RMd)
            .background(Tok.Surface2)
            .padding(horizontal = 28.dp, vertical = 18.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(label, Type.Title, if (enabled) Tok.Text else Tok.TextDim)
            if (detail != null) T(detail, Type.Small, Tok.TextMuted)
        }
        Spacer(Modifier.width(24.dp))
        trailing()
    }
}

/** A choice among a few visible values. Every value is focusable; the chosen one is lit. */
@Composable
fun Choice(
    value: Boolean,
    label: String,
    modifier: Modifier = Modifier,
    key: String? = null,
    default: Boolean = false,
    onClick: () -> Unit,
) {
    Box(
        modifier
            .tvPress(key, default, radius = 28.dp, grow = 1.05f, onClick = onClick)
            .clip(Tok.RPill)
            // Dark glass, not a white veil: an unselected chip stays readable over a bright picture (the live page's sky).
            .background(if (value) Tok.Text else Color(0xFF2B2B2F).copy(alpha = 0.84f))
            .padding(horizontal = 26.dp, vertical = 12.dp),
    ) { T(label, Type.Label, if (value) Tok.OnContrast else Tok.TextSecondary, maxLines = 1) }
}

/** Nothing to show: says so, and offers the way out. */
@Composable
fun EmptyState(icon: ImageVector, title: String, text: String? = null, modifier: Modifier = Modifier, action: (@Composable () -> Unit)? = null) {
    Column(modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        Icon(icon, 64.dp, Tok.TextMuted)
        Spacer(Modifier.height(24.dp))
        T(title, Type.H2)
        if (text != null) {
            Spacer(Modifier.height(10.dp))
            T(text, Type.Body.copy(textAlign = androidx.compose.ui.text.style.TextAlign.Center), Tok.TextMuted, Modifier.widthIn(max = 860.dp))
        }
        if (action != null) {
            Spacer(Modifier.height(32.dp))
            action()
        }
    }
}

@Composable
fun SkeletonBox(modifier: Modifier = Modifier) {
    Box(modifier.clip(Tok.RLg).background(Tok.Surface2))
}

@Composable
fun BrandMark(modifier: Modifier = Modifier, size: Dp = 30.dp) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Icon(SolidIcons.Play, size, Tok.Accent)
        Row {
            T("Proto", Type.H2, Tok.Text)
            T("Flix", Type.H2, Tok.Accent)
        }
    }
}
