package dev.protoflix.mobile.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.ui.composed
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.findRootCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.retry
import org.jetbrains.compose.resources.stringResource
import androidx.compose.ui.unit.sp

/** Text in Geist, the only way this app writes. */
@Composable
fun T(
    text: String,
    style: TextStyle = Type.Body,
    color: Color = Tok.Text,
    modifier: Modifier = Modifier,
    maxLines: Int = Int.MAX_VALUE,
    align: TextAlign? = null,
) {
    BasicText(
        text,
        modifier,
        style = style.copy(color = color, fontFamily = LocalFont.current, textAlign = align ?: TextAlign.Unspecified),
        maxLines = maxLines,
        overflow = TextOverflow.Ellipsis,
    )
}

@Composable
fun Icon(vector: ImageVector, modifier: Modifier = Modifier, size: Dp = 20.dp, tint: Color = Tok.Text) {
    Image(rememberVectorPainter(vector), null, modifier.size(size), colorFilter = ColorFilter.tint(tint))
}

enum class ButtonKind { Contrast, Secondary, Ghost }

/**
 * The web's Button, as a pill: Contrast is the screen's main action, white; Secondary a veil of white that reads over
 * any room, dark or coloured; Ghost only its words. 50 dp high, more than a thumb; it gives a little under the finger.
 */
@Composable
fun Button(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    kind: ButtonKind = ButtonKind.Secondary,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    busy: Boolean = false,
) {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val (ground, ink) = when (kind) {
        ButtonKind.Contrast -> Tok.Text to Tok.OnContrast
        ButtonKind.Secondary -> Color.White.copy(alpha = 0.11f) to Tok.Text
        ButtonKind.Ghost -> Color.Transparent to Tok.Text
    }
    val scale by androidx.compose.animation.core.animateFloatAsState(
        if (pressed && enabled) 0.97f else 1f, androidx.compose.animation.core.spring(dampingRatio = 0.6f, stiffness = 700f), label = "button",
    )
    Row(
        modifier
            .heightIn(min = 50.dp)
            .graphicsLayer { scaleX = scale; scaleY = scale }
            .alpha(if (enabled) (if (pressed && kind == ButtonKind.Contrast) 0.88f else 1f) else 0.4f)
            .clip(Tok.RPill)
            .background(if (pressed && kind != ButtonKind.Contrast) Color.White.copy(alpha = 0.18f) else ground)
            .clickable(source, null, enabled = enabled && !busy, role = Role.Button, onClick = onClick)
            .padding(horizontal = Tok.Sp5),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        if (busy) {
            Spinner(Modifier.size(18.dp), ink)
            Spacer(Modifier.width(Tok.Sp2))
        } else if (icon != null) {
            Icon(icon, size = 18.dp, tint = ink)
            Spacer(Modifier.width(Tok.Sp2))
        }
        T(label, Type.Label.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), ink, maxLines = 1)
    }
}

/** The account's initial in its own colour, drawn from its id: the same on every device. */
@Composable
fun Avatar(name: String, key: String, size: Dp = 40.dp, color: String? = null) {
    Box(Modifier.size(size).background(accountColor(color) ?: sceneTone(key), Tok.RPill), contentAlignment = Alignment.Center) {
        T(name.take(1).uppercase(), Type.Label.copy(fontSize = (size.value * 0.42f).sp, fontWeight = androidx.compose.ui.text.font.FontWeight.Bold), Color.White)
    }
}

/** A round button with an icon only; [label] is what accessibility reads. */
@Composable
fun IconButton(icon: ImageVector, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, ground: Color = Color.Transparent) {
    Box(
        modifier
            .size(48.dp)
            .clip(Tok.RPill)
            .background(ground)
            .clickable(onClickLabel = label, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = label },
        contentAlignment = Alignment.Center,
    ) { Icon(icon, size = 22.dp) }
}

/** A labelled text field, as the web's Field and TextInput. */
@Composable
fun Field(
    label: String,
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    keyboard: KeyboardType = KeyboardType.Text,
    password: Boolean = false,
    error: String? = null,
    placeholder: String? = null,
    ime: ImeAction = ImeAction.Next,
    onDone: () -> Unit = {},
    leading: ImageVector? = null,
    /** A clear button at the end while there is text; [clearLabel] is what accessibility reads. */
    onClear: (() -> Unit)? = null,
    clearLabel: String = "",
) {
    // Focused, the field's edge lights: the one place the eye should be.
    var focused by remember { androidx.compose.runtime.mutableStateOf(false) }
    val edge by androidx.compose.animation.animateColorAsState(
        when {
            error != null -> Tok.Danger
            focused -> Color.White.copy(alpha = 0.55f)
            else -> Color.White.copy(alpha = 0.1f)
        },
        androidx.compose.animation.core.tween(Motion.Normal), label = "field-edge",
    )
    Column(modifier) {
        if (label.isNotEmpty()) {
            T(label, Type.Label, Tok.TextSecondary)
            Spacer(Modifier.height(Tok.Sp2))
        }
        BasicTextField(
            value,
            onValueChange,
            Modifier.onFocusChanged { focused = it.isFocused },
            singleLine = true,
            textStyle = Type.Large.copy(color = Tok.Text, fontFamily = LocalFont.current),
            cursorBrush = SolidColor(Tok.ToneMark),
            keyboardOptions = KeyboardOptions(keyboardType = keyboard, imeAction = ime, autoCorrectEnabled = false),
            keyboardActions = KeyboardActions(onAny = { onDone() }),
            visualTransformation = if (password) PasswordVisualTransformation() else VisualTransformation.None,
            decorationBox = { inner ->
                Box(
                    Modifier
                        .fillMaxWidth()
                        .heightIn(min = 54.dp)
                        .clip(Tok.RLg)
                        .background(Tok.Surface2)
                        .border(1.dp, edge, Tok.RLg)
                        .padding(start = if (leading != null) Tok.Sp3 else Tok.Sp4, end = if (onClear != null) Tok.Sp1 else Tok.Sp4),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        leading?.let {
                            Icon(it, size = 20.dp, tint = if (focused) Tok.Text else Tok.TextMuted)
                            Spacer(Modifier.width(Tok.Sp3))
                        }
                        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                            if (value.isEmpty() && placeholder != null) T(placeholder, Type.Large, Tok.TextDim, maxLines = 1)
                            inner()
                        }
                        if (onClear != null && value.isNotEmpty()) IconButton(Icons.X, clearLabel, onClear)
                    }
                }
            },
        )
        if (error != null) {
            Spacer(Modifier.height(Tok.Sp2))
            T(error, Type.Small, Tok.Danger)
        }
    }
}

/**
 * A title's image, over a ground drawn in the colour of its kind: no image never means a hole (DESIGN.md, « des
 * scènes dessinées »). The title is always written next to it, so the ground stays wordless. [url] is sized by [artUrl].
 */
@Composable
fun Art(url: String?, modifier: Modifier = Modifier, hue: Color = Tok.Surface3, key: String? = null, off: Boolean = false) {
    // [off]: its server does not answer. Dim, and without its colours.
    Box(if (off) modifier.alpha(0.42f) else modifier) {
        // Under the picture, or in its place when there is none or it fails: the title's own drawn scene.
        if (key != null) Scene(key, Modifier.matchParentSize())
        else Box(Modifier.matchParentSize().background(Brush.linearGradient(listOf(hue.copy(alpha = 0.55f), Tok.Surface1))))
        if (url != null) AsyncImage(url, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop, colorFilter = if (off) Greyed else null)
    }
}

private val Greyed = ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })

/** Where the viewer stopped: a thin line in the mark's colour. */
@Composable
fun ProgressLine(fraction: Float, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxWidth().height(3.dp).background(Color.White.copy(alpha = 0.22f))) {
        Box(Modifier.fillMaxWidth(fraction.coerceIn(0f, 1f)).height(3.dp).background(Tok.ToneMark))
    }
}

@Composable
fun Spinner(modifier: Modifier = Modifier.size(28.dp), color: Color = Tok.TextSecondary) {
    val turn by rememberInfiniteTransition().animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Restart))
    Canvas(modifier) {
        drawArc(color, turn, 270f, false, style = Stroke(width = size.minDimension / 9, cap = StrokeCap.Round))
    }
}

/** A page that could not load: what went wrong, in the app's words, and a way to try again. */
@Composable
fun Failure(error: Throwable, onRetry: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
        T(errorText(error), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
        Spacer(Modifier.height(Tok.Sp4))
        val session = LocalSession.current
        Button(stringResource(Res.string.retry), { session.retried++; onRetry() }, icon = Icons.RotateCw)
    }
}

@Composable
fun CenteredSpinner(modifier: Modifier = Modifier) {
    Box(modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Spinner() }
}

/**
 * Something touched: it gives a little under the finger (springs back on release), the room's way of saying the touch
 * landed, then does [onClick]. For cards and tiles; buttons keep their own look.
 */
@Composable
fun Modifier.press(label: String, role: Role = Role.Button, onLongClick: (() -> Unit)? = null, longLabel: String? = null, onClick: () -> Unit): Modifier {
    val source = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by androidx.compose.animation.core.animateFloatAsState(
        if (pressed) 0.96f else 1f, androidx.compose.animation.core.spring(dampingRatio = 0.6f, stiffness = 700f), label = "press",
    )
    return this
        .graphicsLayer { scaleX = scale; scaleY = scale }
        .then(
            if (onLongClick == null) Modifier.clickable(source, null, role = role, onClickLabel = label, onClick = onClick)
            else Modifier.combinedClickable(source, null, role = role, onClickLabel = label, onLongClickLabel = longLabel, onLongClick = onLongClick, onClick = onClick),
        )
}

/**
 * An entrance: the element rises a little and fades in, [index] steps after the first of its group (the web's
 * cascade, 50 ms a step). Once per element: scrolling back does not replay it. Visible at once when Android is asked
 * for no animations (the durations then fall to zero).
 */
@Composable
fun Modifier.rise(index: Int = 0): Modifier {
    val shown = androidx.compose.runtime.saveable.rememberSaveable { androidx.compose.runtime.mutableStateOf(false) }
    val progress = remember { androidx.compose.animation.core.Animatable(if (shown.value) 1f else 0f) }
    androidx.compose.runtime.LaunchedEffect(Unit) {
        if (shown.value) return@LaunchedEffect
        // Android's animation scale (0 when the user turns animations off) reaches the delay too, not only the tween.
        val scale = kotlin.coroutines.coroutineContext[androidx.compose.ui.MotionDurationScale]?.scaleFactor ?: 1f
        if (scale == 0f) {
            progress.snapTo(1f)
            shown.value = true
            return@LaunchedEffect
        }
        kotlinx.coroutines.delay((index.coerceAtMost(8) * Motion.Step * scale).toLong())
        progress.animateTo(1f, androidx.compose.animation.core.tween(Motion.Enter, easing = Motion.Cine))
        shown.value = true
    }
    return graphicsLayer {
        alpha = progress.value
        translationY = (1f - progress.value) * 18.dp.toPx()
    }
}

/** The colour an account chose ("#rrggbb"), as the web draws it; null when it chose none. */
fun accountColor(hex: String?): Color? =
    hex?.removePrefix("#")?.takeIf { it.length == 6 }?.toLongOrNull(16)?.let { Color(0xFF000000 or it) }

/**
 * Room for the keyboard, only as much of it as covers this element: a page above the tab bar (which the keyboard
 * hides) is lifted by the keyboard less what lies below the page, not by the whole keyboard as imePadding would.
 */
fun Modifier.keyboardPadding(): Modifier = composed {
    val density = LocalDensity.current
    val ime = WindowInsets.ime.getBottom(density)
    var below by remember { mutableIntStateOf(0) }
    val pad = with(density) { (ime - below).coerceAtLeast(0).toDp() }
    onGloballyPositioned { c ->
        below = (c.findRootCoordinates().size.height - c.boundsInRoot().bottom).toInt().coerceAtLeast(0)
    }.padding(bottom = pad)
}
