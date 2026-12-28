package dev.protoflix.mobile.books

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import dev.protoflix.core.books.Paper
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.reader_close
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalFont
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.keyboardPadding
import org.jetbrains.compose.resources.stringResource
import kotlin.math.roundToInt

/** The reader's bars and panels are cut from the book's own paper. */
internal class Ink(p: Paper) {
    val paper = Color(p.paper)
    val ink = Color(p.ink)
    val soft = Color(p.soft)
    val accent = Color(p.accent)
    val raise = Color(p.raise)
    val dim = Color(p.dim)
    val dark = p.isDark
}

@Composable
internal fun Tap(icon: ImageVector, label: String, ink: Ink, modifier: Modifier = Modifier, tint: Color = ink.ink, onClick: () -> Unit) {
    Box(
        modifier.size(48.dp).clip(Tok.RPill).clickable(role = Role.Button, onClickLabel = label, onClick = onClick).semantics { contentDescription = label },
        contentAlignment = Alignment.Center,
    ) { Icon(icon, size = 22.dp, tint = tint) }
}

/** A button on the paper; [strong], the one to press. */
@Composable
internal fun InkButton(label: String, ink: Ink, modifier: Modifier = Modifier, strong: Boolean = false, onClick: () -> Unit) {
    Box(
        modifier.heightIn(min = 44.dp).clip(Tok.RPill).background(if (strong) ink.ink else ink.ink.copy(alpha = 0.08f)).clickable(role = Role.Button, onClickLabel = label, onClick = onClick)
            .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
        contentAlignment = Alignment.Center,
    ) { T(label, Type.Label.copy(fontWeight = FontWeight.SemiBold), if (strong) ink.paper else ink.ink, maxLines = 2) }
}

/** One of a few, all in sight. */
@Composable
internal fun <V> Choices(values: List<Pair<V, String>>, current: V, ink: Ink, onPick: (V) -> Unit) {
    Row(Modifier.fillMaxWidth().background(ink.ink.copy(alpha = 0.07f), Tok.RLg).padding(3.dp), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
        for ((v, label) in values) {
            val on = v == current
            val ground by animateColorAsState(if (on) ink.ink else Color.Transparent, tween(Motion.Fast), label = "choice")
            Box(
                Modifier.weight(1f).heightIn(min = 42.dp).clip(RoundedCornerShape(11.dp)).background(ground).clickable(role = Role.RadioButton, onClickLabel = label) { onPick(v) }.semantics { selected = on }.padding(horizontal = 4.dp),
                contentAlignment = Alignment.Center,
            ) { T(label, Type.Small.copy(fontWeight = FontWeight.SemiBold), if (on) ink.paper else ink.ink, maxLines = 1) }
        }
    }
}

@Composable
internal fun Switch(label: String, hint: String?, on: Boolean, ink: Ink, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(Tok.RMd).clickable(role = Role.Switch, onClickLabel = label) { onChange(!on) }.semantics { selected = on }.padding(vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            T(label, Type.Label, ink.ink)
            hint?.let { T(it, Type.Caption, ink.dim) }
        }
        Spacer(Modifier.width(Tok.Sp3))
        val ground by animateColorAsState(if (on) ink.accent else ink.ink.copy(alpha = 0.2f), tween(Motion.Fast), label = "switch")
        val at by androidx.compose.animation.core.animateDpAsState(if (on) 21.dp else 3.dp, tween(Motion.Normal, easing = Motion.Out), label = "knob")
        Box(Modifier.size(46.dp, 28.dp).background(ground, Tok.RPill)) { Box(Modifier.offset(x = at, y = 3.dp).size(22.dp).background(ink.paper, Tok.RPill)) }
    }
}

/** A line to slide along. [onMove] while the finger is on it, [onDone] where it lets go. */
@Composable
internal fun Slide(value: Float, label: String, ink: Ink, modifier: Modifier = Modifier, marks: List<Float> = emptyList(), onMove: (Float) -> Unit = {}, onDone: (Float) -> Unit) {
    var held by remember { mutableStateOf<Float?>(null) }
    val move by rememberUpdatedState(onMove)
    val done by rememberUpdatedState(onDone)
    val thick by androidx.compose.animation.core.animateFloatAsState(if (held != null) 1.6f else 1f, tween(Motion.Fast), label = "slide")
    Box(
        modifier.fillMaxWidth().height(44.dp).semantics {
            contentDescription = label
            progressBarRangeInfo = ProgressBarRangeInfo(value, 0f..1f)
            setProgress { done(it.coerceIn(0f, 1f)); true }
        }.pointerInput(Unit) {
            val pad = 10.dp.toPx()
            fun at(x: Float) = ((x - pad) / (size.width - 2 * pad)).coerceIn(0f, 1f)
            awaitPointerEventScope {
                while (true) {
                    val down = awaitPointerEvent().changes.firstOrNull { it.pressed } ?: continue
                    down.consume()
                    held = at(down.position.x)
                    move(held!!)
                    while (true) {
                        val c = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                        c.consume()
                        if (!c.pressed) break
                        held = at(c.position.x)
                        move(held!!)
                    }
                    held?.let(done)
                    held = null
                }
            }
        }.drawBehind {
            val pad = 10.dp.toPx()
            val room = size.width - 2 * pad
            val h = 4.dp.toPx() * thick
            val at = pad + room * (held ?: value).coerceIn(0f, 1f)
            val y = center.y - h / 2
            drawRoundRect(ink.ink.copy(alpha = 0.16f), Offset(pad, y), Size(room, h), CornerRadius(h))
            drawRoundRect(ink.accent, Offset(pad, y), Size(at - pad, h), CornerRadius(h))
            for (m in marks) drawCircle(ink.ink.copy(alpha = 0.55f), 1.5.dp.toPx(), Offset(pad + room * m, center.y - 9.dp.toPx()))
            drawCircle(ink.accent, 8.dp.toPx() * (1f + (thick - 1f) * 0.4f), Offset(at, center.y))
        },
    )
}

/** A panel rising from the bottom of the page: pulled down, touched beside, or « retour », it goes. */
@Composable
internal fun Sheet(shown: Boolean, title: String, ink: Ink, onClose: () -> Unit, veil: Float = 0.45f, tallest: Float = 0.82f, content: @Composable ColumnScope.() -> Unit) {
    SystemBack(shown, onClose)
    val close = stringResource(Res.string.reader_close)
    AnimatedVisibility(shown, enter = fadeIn(tween(Motion.Normal)), exit = fadeOut(tween(Motion.Normal))) {
        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = veil)).pointerInput(Unit) { detectTapGestures { onClose() } })
    }
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val most = maxHeight * tallest
        AnimatedVisibility(
            shown, Modifier.align(Alignment.BottomCenter),
            enter = slideInVertically(tween(420, easing = Motion.Cine)) { it }, exit = slideOutVertically(tween(Motion.Normal, easing = Motion.In)) { it },
        ) {
            var pulled by remember { mutableFloatStateOf(0f) }
            val shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp)
            Column(
                Modifier.offset { IntOffset(0, pulled.roundToInt()) }.widthIn(max = 620.dp).fillMaxWidth().heightIn(max = most).clip(shape).background(ink.raise).border(1.dp, ink.ink.copy(alpha = 0.08f), shape)
                    // What is touched here is not touched behind.
                    .clickable(remember { MutableInteractionSource() }, null) {}
                    .windowInsetsPadding(WindowInsets.navigationBars).keyboardPadding(),
            ) {
                Row(
                    Modifier.fillMaxWidth().pointerInput(Unit) {
                        val enough = 90.dp.toPx()
                        detectVerticalDragGestures(onDragEnd = { if (pulled > enough) onClose() else pulled = 0f }, onDragCancel = { pulled = 0f }) { c, by ->
                            c.consume()
                            pulled = (pulled + by).coerceAtLeast(0f)
                        }
                    }.padding(start = Tok.Sp5, end = Tok.Sp2, top = Tok.Sp2),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    T(title, Type.Heading, ink.ink, Modifier.weight(1f), maxLines = 1)
                    Tap(Icons.X, close, ink, tint = ink.dim, onClick = onClose)
                }
                content()
            }
        }
    }
}

/** Words typed on the paper. */
@Composable
internal fun InkField(value: String, hint: String, ink: Ink, modifier: Modifier = Modifier, lines: Int = 1, onDone: () -> Unit = {}, onChange: (String) -> Unit) {
    BasicTextField(
        value, onChange, modifier.fillMaxWidth().background(ink.ink.copy(alpha = 0.07f), Tok.RLg).padding(horizontal = Tok.Sp4, vertical = Tok.Sp3).semantics { contentDescription = hint },
        singleLine = lines == 1, minLines = lines, maxLines = maxOf(1, lines * 2),
        textStyle = Type.Body.copy(color = ink.ink, fontFamily = LocalFont.current), cursorBrush = SolidColor(ink.accent),
        keyboardOptions = KeyboardOptions(imeAction = if (lines == 1) ImeAction.Search else ImeAction.Default), keyboardActions = KeyboardActions(onSearch = { onDone() }),
        decorationBox = { inner -> Box { if (value.isEmpty()) T(hint, Type.Body, ink.dim, maxLines = 1); inner() } },
    )
}
