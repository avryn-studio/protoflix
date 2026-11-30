package dev.protoflix.mobile.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.width
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.cancel
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource

/**
 * A question before an action that cannot be taken back (DESIGN.md: destructive, always confirmed). [action] names the
 * action itself, never "OK": "Arrêter la lecture".
 */
@Composable
fun Confirm(title: String, detail: String?, action: String, onConfirm: () -> Unit, onDismiss: () -> Unit) {
    SystemBack(enabled = true, onBack = onDismiss)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null, onClick = onDismiss)
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.widthIn(max = 420.dp).padding(Tok.Sp6).fillMaxWidth().background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.padding(Tok.Sp6),
        ) {
            T(title, Type.Heading)
            detail?.let {
                Spacer(Modifier.height(Tok.Sp2))
                T(it, Type.Body, Tok.TextSecondary)
            }
            Spacer(Modifier.height(Tok.Sp6))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, Alignment.End)) {
                Button(stringResource(Res.string.cancel), onDismiss, kind = ButtonKind.Ghost)
                Button(action, { onDismiss(); onConfirm() }, kind = ButtonKind.Contrast)
            }
        }
    }
}

/** One short line at the bottom of the page, for three seconds: what an action did, or why it did not. */
class Notice {
    var text by mutableStateOf<String?>(null)
        private set
    private var serial by mutableStateOf(0)
    private var action by mutableStateOf<Pair<String, () -> Unit>?>(null)

    /** With an [action] (« Annuler »), the line stays a little longer and offers it. */
    fun show(text: String, action: String? = null, run: (() -> Unit)? = null) {
        this.text = text
        this.action = if (action != null && run != null) action to run else null
        serial++
    }

    @Composable
    fun Host(modifier: Modifier = Modifier) {
        LaunchedEffect(serial) {
            if (text != null) {
                delay(if (action != null) 5200 else 3200)
                text = null
                action = null
            }
        }
        AnimatedVisibility(text != null, modifier, enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.fillMaxWidth().padding(Tok.Sp4), contentAlignment = Alignment.BottomCenter) {
                val a = action
                Row(Modifier.background(Tok.Surface3, Tok.RMd).padding(start = Tok.Sp4, end = if (a != null) Tok.Sp2 else Tok.Sp4), verticalAlignment = Alignment.CenterVertically) {
                    T(text.orEmpty(), Type.Label, Tok.Text, Modifier.weight(1f, fill = false).padding(vertical = Tok.Sp3))
                    if (a != null) {
                        Spacer(Modifier.width(Tok.Sp2))
                        T(
                            a.first, Type.Label, Tok.Info,
                            Modifier.clip(Tok.RSm).press(a.first) { text = null; action = null; a.second() }.padding(horizontal = Tok.Sp3, vertical = Tok.Sp3),
                        )
                    }
                }
            }
        }
    }
}
