package dev.protoflix.tv.ui.design

import android.view.KeyEvent as NativeKey
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.unit.dp
import dev.protoflix.tv.ui.Entry
import dev.protoflix.tv.ui.LocalNav
import kotlinx.coroutines.delay

/** One thing a menu does; [on]: the value chosen now. */
class MenuItem(val label: String, val icon: ImageVector, val on: Boolean = false, val run: () -> Unit)

/**
 * The short menu over a page: what else can be done with an album or a song, opened by OK held or by a key of the
 * player. One at a time, for the whole app; Back closes it and the focus returns where it stood.
 */
object Menu {
    internal class Shown(val title: String, val line: String?, val cover: Pair<String?, String>?, val items: List<MenuItem>)

    internal var shown by mutableStateOf<Shown?>(null)
        private set
    /** A word of what was done, a few seconds. */
    internal var said by mutableStateOf<String?>(null)

    val open: Boolean get() = shown != null

    /** [cover]: the picture's address and the id its drawn scene comes from. */
    fun show(title: String, line: String? = null, cover: Pair<String?, String>? = null, items: List<MenuItem>) {
        if (items.isNotEmpty()) shown = Shown(title, line, cover, items)
    }

    fun close() { shown = null }

    fun say(text: String) { said = text }
}

@Composable
fun MenuHost() {
    Menu.said?.let { text ->
        LaunchedEffect(text) { delay(2_600); if (Menu.said == text) Menu.said = null }
        Box(Modifier.fillMaxSize().padding(bottom = 48.dp), contentAlignment = Alignment.BottomCenter) {
            Box(Modifier.clip(Tok.RPill).background(Tok.FloatBg).padding(horizontal = 32.dp, vertical = 16.dp)) { T(text, Type.Label, maxLines = 1) }
        }
    }
    val nav = LocalNav.current
    val m = Menu.shown
    // Where the focus stood, given back once the menu is gone: left to itself it goes to the page's first key.
    val from = remember { arrayOfNulls<Any>(2) }
    LaunchedEffect(m == null) {
        val entry = from[0] as? Entry ?: return@LaunchedEffect
        if (m != null) return@LaunchedEffect
        from[0] = null
        withFrameNanos { }
        if (nav.current !== entry) return@LaunchedEffect
        val key = (from[1] as? String)?.let { entry.focus.requesters[it] }
        if (key == null || runCatching { key.requestFocus() }.isFailure) entry.focus.restore()
    }
    if (m == null) return
    remember(m) { from[0] = nav.current; from[1] = nav.current.focus.key; m }
    val rows = remember(m) { List(m.items.size) { FocusRequester() } }
    var at by remember(m) { mutableStateOf(m.items.indexOfFirst { it.on }.coerceAtLeast(0)) }
    var holds by remember(m) { mutableStateOf(false) }
    // The OK that opened the menu is still down: its repeats and its release are not for the menu.
    val released = remember(m) { booleanArrayOf(false) }
    LaunchedEffect(m, holds) {
        if (!holds) {
            withFrameNanos { }
            runCatching { rows[at].requestFocus() }
        }
    }
    BackHandler { Menu.close() }
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.width(720.dp).clip(Tok.RLg).background(Tok.FloatBg).padding(40.dp)
                .onFocusChanged { holds = it.hasFocus }
                .focusProperties { onExit = { cancelFocusChange() } }
                .focusGroup()
                .onPreviewKeyEvent { e ->
                    val down = e.type == KeyEventType.KeyDown
                    when (e.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_DPAD_UP, NativeKey.KEYCODE_DPAD_DOWN -> {
                            if (down) {
                                at = (at + if (e.nativeKeyEvent.keyCode == NativeKey.KEYCODE_DPAD_UP) -1 else 1).coerceIn(m.items.indices)
                                runCatching { rows[at].requestFocus() }
                            }
                            true
                        }
                        NativeKey.KEYCODE_DPAD_LEFT, NativeKey.KEYCODE_DPAD_RIGHT -> true
                        // Taken here: left to the app, Back turned the page under the menu instead (2026-12-23).
                        NativeKey.KEYCODE_BACK -> { if (down) Menu.close(); true }
                        NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_NUMPAD_ENTER -> when {
                            down && e.nativeKeyEvent.repeatCount == 0 -> { released[0] = true; false }
                            else -> !released[0]
                        }
                        else -> false
                    }
                },
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(Modifier.padding(bottom = 18.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                m.cover?.let { (url, id) -> Box(Modifier.size(84.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(url, id, ArtWidth.Large, Modifier.fillMaxSize()) } }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    T(m.title, Type.Title, maxLines = 1)
                    m.line?.takeIf { it.isNotBlank() }?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
                }
            }
            m.items.forEachIndexed { i, item ->
                Row(
                    Modifier.fillMaxWidth().focusRequester(rows[i])
                        .tvPress(radius = 12.dp, grow = 1.01f) { Menu.close(); item.run() }
                        .clip(Tok.RMd).background(Color.White.copy(alpha = 0.06f)).padding(horizontal = 24.dp, vertical = 17.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp),
                ) {
                    Icon(item.icon, 28.dp)
                    T(item.label, Type.Label, modifier = Modifier.weight(1f), maxLines = 1)
                    if (item.on) Icon(Icons.Check, 26.dp)
                }
            }
        }
    }
}
