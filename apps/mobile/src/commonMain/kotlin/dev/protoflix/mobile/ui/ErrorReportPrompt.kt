package dev.protoflix.mobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ErrorReports
import dev.protoflix.core.api.answerErrorReports
import dev.protoflix.core.api.errorReports
import dev.protoflix.core.api.events
import dev.protoflix.core.api.reportText
import dev.protoflix.core.api.sendErrorReports
import dev.protoflix.core.api.setErrorReportMode
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.report_copied
import dev.protoflix.mobile.res.report_copy
import dev.protoflix.mobile.res.report_decline
import dev.protoflix.mobile.res.report_hide
import dev.protoflix.mobile.res.report_later
import dev.protoflix.mobile.res.report_never
import dev.protoflix.mobile.res.report_never_done
import dev.protoflix.mobile.res.report_send
import dev.protoflix.mobile.res.report_send_failed
import dev.protoflix.mobile.res.report_sent
import dev.protoflix.mobile.res.report_show_copy
import dev.protoflix.mobile.res.report_show_send
import dev.protoflix.mobile.res.report_text_copy
import dev.protoflix.mobile.res.report_text_send
import dev.protoflix.mobile.res.report_title
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/*
 * The window that asks the admin, at each important error, whether to hand its report to the ProtoFlix team
 * (ADR 0053 § 2 and 5): the same route as the web, the same answers. Read when the app opens, then each time the
 * server says so (error_report.pending, on its event stream). « Plus tard » puts it off until the next notice.
 */
@Composable
fun ErrorReportHost(admin: Boolean) {
    if (!admin) return
    val api = LocalSession.current.api ?: return
    var state by remember { mutableStateOf<ErrorReports?>(null) }
    var later by remember { mutableStateOf(emptySet<String>()) }
    val notice = remember { Notice() }

    LaunchedEffect(api) {
        suspend fun read() {
            // An admin signed in by quick code is refused admin routes until the password: nothing to show then.
            state = runCatching { api.errorReports() }.getOrNull()
        }
        read()
        var last: String? = null
        var wait = 1_000L
        while (true) {
            var heard = false
            try {
                last = api.events(listOf("error_report"), last) { heard = true; later = emptySet(); read() }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
            }
            if (heard) wait = 1_000L
            delay(wait)
            wait = (wait * 2).coerceAtMost(30_000L)
            if (!heard) read()
        }
    }

    val s = state
    val items = s?.toAsk(later).orEmpty()
    if (s != null && items.isNotEmpty()) {
        ErrorReportWindow(s, items.size, reportText(items),
            onLater = { later = later + items.map { it.id } },
            onAnswered = { state = s.copy(pending = s.pending.filterNot { p -> items.any { it.id == p.id } }) },
            ids = items.map { it.id }, messages = items.map { it.message }, notice = notice)
    }
    // The line says what an answer did, at the bottom of the screen, above the tab bar and inside the safe area.
    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(bottom = 72.dp), contentAlignment = Alignment.BottomCenter) {
        notice.Host()
    }
}

@Composable
private fun ErrorReportWindow(
    s: ErrorReports,
    count: Int,
    text: String,
    ids: List<String>,
    messages: List<String>,
    onLater: () -> Unit,
    onAnswered: () -> Unit,
    notice: Notice,
) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    var shown by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }

    fun act(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                block()
            } finally {
                busy = false
            }
        }
    }

    SystemBack(enabled = true, onBack = onLater)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.widthIn(max = 480.dp).padding(Tok.Sp4).fillMaxWidth().background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.padding(Tok.Sp6)
                .verticalScroll(rememberScrollState()),
        ) {
            T(pluralStringResource(Res.plurals.report_title, count, count), Type.Heading)
            Spacer(Modifier.height(Tok.Sp4))
            messages.take(5).forEach { m ->
                T(m, Type.Label, Tok.Text, Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3))
                Spacer(Modifier.height(Tok.Sp2))
            }
            Spacer(Modifier.height(Tok.Sp2))
            T(stringResource(if (s.canSend) Res.string.report_text_send else Res.string.report_text_copy), Type.Body, Tok.TextSecondary)
            Spacer(Modifier.height(Tok.Sp3))
            T(
                stringResource(if (shown) Res.string.report_hide else if (s.canSend) Res.string.report_show_send else Res.string.report_show_copy),
                Type.Label, Tok.TextSecondary, Modifier.clickable { shown = !shown }.padding(vertical = Tok.Sp2),
            )
            if (shown) {
                Box(Modifier.fillMaxWidth().heightIn(max = 320.dp).background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3)
                    .verticalScroll(rememberScrollState()).horizontalScroll(rememberScrollState())) {
                    // Monospace, as the report is copied: what is shown is exactly what leaves.
                    BasicText(text, style = Type.Caption.copy(color = Tok.Text, fontFamily = FontFamily.Monospace))
                }
            }
            Spacer(Modifier.height(Tok.Sp6))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, Alignment.End)) {
                Button(stringResource(Res.string.report_later), onLater, kind = ButtonKind.Ghost, enabled = !busy)
                Button(stringResource(Res.string.report_decline), {
                    act {
                        runCatching { api.answerErrorReports(ids, "declined") }
                        onAnswered()
                    }
                }, kind = ButtonKind.Secondary, enabled = !busy)
            }
            Spacer(Modifier.height(Tok.Sp2))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, Alignment.End)) {
                if (s.canSend) {
                    Button(pluralStringResource(Res.plurals.report_copy, count), {
                        clipboard.setText(AnnotatedString(text))
                        act {
                            notice.show(getString(Res.string.report_copied))
                            runCatching { api.answerErrorReports(ids, "copied") }
                            onAnswered()
                        }
                    }, kind = ButtonKind.Ghost, enabled = !busy)
                    Button(pluralStringResource(Res.plurals.report_send, count), {
                        act {
                            runCatching { api.sendErrorReports(ids) }
                                .onSuccess { n -> notice.show(getString(Res.string.report_sent, n)); onAnswered() }
                                .onFailure { notice.show(getString(Res.string.report_send_failed)); shown = true }
                        }
                    }, kind = ButtonKind.Contrast, busy = busy)
                } else {
                    Button(pluralStringResource(Res.plurals.report_copy, count), {
                        clipboard.setText(AnnotatedString(text))
                        act {
                            notice.show(getString(Res.string.report_copied))
                            runCatching { api.answerErrorReports(ids, "copied") }
                            onAnswered()
                        }
                    }, kind = ButtonKind.Contrast, busy = busy)
                }
            }
            Spacer(Modifier.height(Tok.Sp4))
            T(stringResource(Res.string.report_never), Type.Caption, Tok.TextSecondary,
                Modifier.align(Alignment.End).clickable(enabled = !busy) {
                    act {
                        runCatching { api.setErrorReportMode("never") }
                            .onSuccess { notice.show(getString(Res.string.report_never_done)); onAnswered() }
                    }
                }.padding(vertical = Tok.Sp2))
        }
    }
}
