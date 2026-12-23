package dev.protoflix.tv.remote

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import dev.protoflix.core.remote.RemoteTyping

/**
 * The text field of the page in front, which a phone may fill with its own keyboard (ADR 0044). Fields that hold a
 * secret are never offered: what is typed passes by the server, and its text shows on the phones that drive this TV.
 * Read and changed on the main thread.
 */
object PhoneTyping {
    private class Field(val id: Int) {
        var label = ""
        var text = ""
        var set: (String) -> Unit = {}
        var done: () -> Unit = {}
    }

    private val open = ArrayList<Field>()
    private var ids = 0

    /** What the phone is told; null when nothing waits for text. */
    fun state(): RemoteTyping? = open.lastOrNull()?.let { RemoteTyping(it.id, it.label, it.text) }

    /** The whole text of the field, as the phone shows it. False: no field is open. */
    fun type(text: String, submit: Boolean): Boolean {
        val f = open.lastOrNull() ?: return false
        f.set(text)
        if (submit) f.done()
        return true
    }

    /** Offers a field while [active]: on screen for a page's own keyboard, focused for the others. */
    @Composable
    fun Offer(label: String, text: String, active: Boolean = true, onDone: () -> Unit = {}, set: (String) -> Unit) {
        val f = remember { Field(++ids) }
        SideEffect {
            f.label = label
            f.text = text
            f.set = set
            f.done = onDone
        }
        DisposableEffect(active) {
            if (active) {
                open.add(f)
                RemoteHub.changed()
            }
            onDispose {
                if (open.remove(f)) RemoteHub.changed()
            }
        }
        LaunchedEffect(text) { if (active) RemoteHub.changed() }
    }
}
