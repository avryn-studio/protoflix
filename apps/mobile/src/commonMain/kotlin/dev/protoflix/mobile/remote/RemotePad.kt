package dev.protoflix.mobile.remote

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.remote_down
import dev.protoflix.mobile.res.remote_left
import dev.protoflix.mobile.res.remote_ok
import dev.protoflix.mobile.res.remote_right
import dev.protoflix.mobile.res.remote_up
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.channels.Channel
import org.jetbrains.compose.resources.stringResource
import kotlin.math.abs

/**
 * The keys pressed, sent one after the other: side by side, two could reach the TV in the other order. A key held asks
 * for more only once the last one has gone, so that nothing goes on moving after the finger is lifted.
 */
class KeyQueue {
    private val queue = Channel<RemoteCommand>(Channel.UNLIMITED)
    private var pending = 0

    /** A press. Past [MOST] waiting, the TV does not follow: more would only run later, out of sight. */
    fun press(c: RemoteCommand) {
        if (pending >= MOST) return
        pending++
        queue.trySend(c)
    }

    /** The same key, held down. */
    fun again(c: RemoteCommand) {
        if (pending == 0) press(c)
    }

    /** Sends until cancelled. A key that did not leave takes with it those that wait. */
    suspend fun run(send: suspend (RemoteCommand) -> Boolean) {
        try {
            for (c in queue) {
                val gone = send(c)
                pending--
                if (!gone) clear()
            }
        } finally {
            clear()
            pending = 0
        }
    }

    private fun clear() {
        while (queue.tryReceive().isSuccess) pending--
    }

    private companion object {
        const val MOST = 12
    }
}

/** The key under a touch at ([x], [y]) of a pad of [size]: OK in the middle, an arrow in the ring, null outside. */
internal fun padKey(x: Float, y: Float, size: Float): String? {
    val r = size / 2
    val dx = x - r
    val dy = y - r
    val far = dx * dx + dy * dy
    return when {
        far > r * r -> null
        far <= (r * CENTER) * (r * CENTER) -> "ok"
        abs(dx) > abs(dy) -> if (dx > 0) "right" else "left"
        else -> if (dy > 0) "down" else "up"
    }
}

private const val CENTER = 0.42f
private const val HOLD_MS = 420L
private const val AGAIN_MS = 110L

/** Pressed at once under the finger, then again and again while it stays there. [press]'s argument: held. */
@Composable
internal fun Modifier.held(what: Any?, onHeld: (Boolean) -> Unit = {}, press: (Boolean) -> Unit): Modifier {
    val haptics = LocalHapticFeedback.current
    val act by rememberUpdatedState(press)
    return pointerInput(what) {
        awaitEachGesture {
            awaitFirstDown().consume()
            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            onHeld(true)
            act(false)
            try {
                var wait = HOLD_MS
                while (withTimeoutOrNull(wait) { waitForUpOrCancellation(); true } == null) {
                    act(true)
                    wait = AGAIN_MS
                }
            } finally {
                onHeld(false)
            }
        }
    }
}

/** The arrows around OK, as on the TV's remote: a ring under the thumb, each arrow repeating while it is held. */
@Composable
internal fun Pad(size: Dp, press: (key: String, held: Boolean) -> Unit) {
    val haptics = LocalHapticFeedback.current
    val act by rememberUpdatedState(press)
    var down by remember { mutableStateOf<String?>(null) }
    Box(
        Modifier.size(size).pointerInput(Unit) {
            awaitEachGesture {
                val at = awaitFirstDown()
                val key = padKey(at.position.x, at.position.y, this.size.width.toFloat()) ?: return@awaitEachGesture
                at.consume()
                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                down = key
                try {
                    if (key == "ok") {
                        // OK acts as the finger lifts; held, it asks for the TV's short menu instead.
                        var up = false
                        if (withTimeoutOrNull(HOLD_MS) { up = waitForUpOrCancellation() != null; true } != null) {
                            if (up) act("ok", false)
                        } else {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            act("menu", false)
                            waitForUpOrCancellation()
                        }
                    } else {
                        act(key, false)
                        var wait = HOLD_MS
                        while (withTimeoutOrNull(wait) { waitForUpOrCancellation(); true } == null) {
                            act(key, true)
                            wait = AGAIN_MS
                        }
                    }
                } finally {
                    down = null
                }
            }
        },
    ) {
        Canvas(Modifier.fillMaxSize()) {
            drawCircle(Tok.Surface2)
            val from = when (down) { "right" -> -45f; "down" -> 45f; "left" -> 135f; "up" -> 225f; else -> null }
            if (from != null) drawArc(Tok.SurfaceHover, from, 90f, useCenter = true, topLeft = Offset.Zero, size = Size(this.size.width, this.size.height))
            drawCircle(Tok.Border, radius = this.size.minDimension / 2 - 0.5.dp.toPx(), style = Stroke(1.dp.toPx()))
            // The gap around OK keeps the thumb from taking one for the other.
            drawCircle(Tok.Bg, radius = this.size.minDimension / 2 * CENTER + 3.dp.toPx())
            drawCircle(if (down == "ok") Tok.SurfaceHover else Tok.Surface3, radius = this.size.minDimension / 2 * CENTER)
        }
        val edge = size * 0.07f
        Arrow(RemoteIcons.ChevronUp, stringResource(Res.string.remote_up), Modifier.align(Alignment.TopCenter).padding(top = edge)) { act("up", false) }
        Arrow(RemoteIcons.ChevronDown, stringResource(Res.string.remote_down), Modifier.align(Alignment.BottomCenter).padding(bottom = edge)) { act("down", false) }
        Arrow(RemoteIcons.ChevronLeft, stringResource(Res.string.remote_left), Modifier.align(Alignment.CenterStart).padding(start = edge)) { act("left", false) }
        Arrow(RemoteIcons.ChevronRight, stringResource(Res.string.remote_right), Modifier.align(Alignment.CenterEnd).padding(end = edge)) { act("right", false) }
        val ok = stringResource(Res.string.remote_ok)
        Box(Modifier.align(Alignment.Center).size(size * CENTER).reads(ok) { act("ok", false) }, contentAlignment = Alignment.Center) { T(ok, Type.Heading, maxLines = 1) }
    }
}

/** The touch is the ring's; a screen reader finds each key by its name here. */
@Composable
private fun Arrow(icon: ImageVector, name: String, modifier: Modifier, press: () -> Unit) {
    Box(modifier.size(48.dp).reads(name, press), contentAlignment = Alignment.Center) { Icon(icon, size = 28.dp, tint = Color.White) }
}

internal fun Modifier.reads(name: String, press: () -> Unit): Modifier = semantics(mergeDescendants = true) {
    contentDescription = name
    role = Role.Button
    onClick { press(); true }
}
