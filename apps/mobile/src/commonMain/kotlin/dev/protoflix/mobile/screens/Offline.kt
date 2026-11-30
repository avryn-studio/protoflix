package dev.protoflix.mobile.screens

import dev.protoflix.mobile.res.offline_open_none
import dev.protoflix.mobile.res.offline_open_with
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.protoflix.core.offline.Kept
import dev.protoflix.core.offline.KeptTitle
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.keep_about
import dev.protoflix.mobile.res.keep_added
import dev.protoflix.mobile.res.keep_high
import dev.protoflix.mobile.res.keep_low
import dev.protoflix.mobile.res.keep_medium
import dev.protoflix.mobile.res.keep_original
import dev.protoflix.mobile.res.keep_original_detail
import dev.protoflix.mobile.res.keep_title
import dev.protoflix.mobile.res.offline_failed_conversion
import dev.protoflix.mobile.res.offline_failed_fetch
import dev.protoflix.mobile.res.offline_failed_gone
import dev.protoflix.mobile.res.offline_fetching
import dev.protoflix.mobile.res.offline_fetching_start
import dev.protoflix.mobile.res.offline_wait_network
import dev.protoflix.mobile.res.offline_wait_retry
import dev.protoflix.mobile.res.offline_wait_wifi
import dev.protoflix.mobile.res.offline_no_network
import dev.protoflix.mobile.res.offline_preparing
import dev.protoflix.mobile.res.offline_preparing_pct
import dev.protoflix.mobile.res.offline_remove
import dev.protoflix.mobile.res.offline_remove_detail
import dev.protoflix.mobile.res.offline_remove_title
import dev.protoflix.mobile.res.offline_retry
import dev.protoflix.mobile.res.offline_title
import dev.protoflix.mobile.res.offline_watched
import dev.protoflix.mobile.res.title_keep
import dev.protoflix.mobile.res.title_kept
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.errorMessage
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/** The account's copies on this device, in a stable order: series together, episodes in turn. */
@Composable
fun keptHere(): List<Kept> {
    val session = LocalSession.current
    val all by session.shelf.items.collectAsState()
    return all.filter { it.server == session.server && it.account == session.accountId }
        .sortedWith(compareBy({ it.seriesTitle ?: it.title }, { it.episodeLine }))
}

/**
 * A row of the home page, beside what is being watched (mobile plan, step 7): the titles kept on the device. A touch
 * plays a copy that is all here, from its file; one still on its way opens its page.
 */
@Composable
fun KeptShelf() {
    val kept = keptHere()
    if (kept.isEmpty()) return
    val nav = LocalNav.current
    Shelf(stringResource(Res.string.offline_title)) {
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(kept, key = { it.copyId }) { k ->
                KeptCard(k) { if (k.state == Kept.KEPT) nav.open(Route.Kept(k.copyId)) else nav.open(Route.Title(k.seriesId ?: k.itemId)) }
            }
        }
    }
}

@Composable
private fun KeptCard(k: Kept, onClick: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    Column(Modifier.width(200.dp).clickable(role = Role.Button, onClickLabel = k.title, onClick = onClick)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(Tok.RMd)) {
            Art(artUrl(base, k.image, ArtWidth.Medium), Modifier.fillMaxSize(), hueOf(k.kind), key = k.itemId)
            when (k.state) {
                Kept.KEPT -> if (k.durationMs > 0 && k.positionMs > 0) {
                    ProgressLine(if (k.completed) 1f else k.positionMs.toFloat() / k.durationMs, Modifier.align(Alignment.BottomStart))
                }
                Kept.FAILED -> Unit
                else -> ProgressLine(fractionOf(k), Modifier.align(Alignment.BottomStart))
            }
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(k.seriesTitle ?: k.title, Type.Small, Tok.TextSecondary, maxLines = 1)
        T(stateLine(k), Type.Caption, if (k.state == Kept.FAILED) Tok.Danger else Tok.TextDim, maxLines = 1)
    }
}

private fun fractionOf(k: Kept): Float = when (k.state) {
    Kept.PREPARING -> (k.serverProgress ?: 0.0).toFloat()
    Kept.FETCHING -> if (k.sizeBytes > 0) k.done.toFloat() / k.sizeBytes else 0f
    else -> 1f
}

/** Where a copy stands, in one line: its episode once here, else how far it got. */
@Composable
private fun stateLine(k: Kept): String = when (k.state) {
    Kept.KEPT -> k.episodeLine ?: listOfNotNull(
        k.durationMs.takeIf { it > 0 }?.let { duration(it) },
        k.sizeBytes.takeIf { it > 0 }?.let { bytes(it) },
    ).joinToString(" · ")
    Kept.PREPARING -> k.serverProgress?.let { stringResource(Res.string.offline_preparing_pct, (it * 100).toInt()) }
        ?: stringResource(Res.string.offline_preparing)
    Kept.FETCHING -> waitingText(k.waiting)
        ?: if (k.done > 0 && k.sizeBytes > 0) stringResource(Res.string.offline_fetching, bytes(k.done), bytes(k.sizeBytes))
        else stringResource(Res.string.offline_fetching_start)
    else -> stringResource(failureText(k.failure))
}

/**
 * The home page without a network: what is kept on the device, to watch, try again or remove. Nothing else can be
 * shown, so it is a list rather than a row.
 */
@Composable
fun KeptList(kept: List<Kept>, modifier: Modifier = Modifier) {
    val nav = LocalNav.current
    val keep = LocalKeep.current
    LazyColumn(modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
        item(key = "head") {
            Column(Modifier.padding(horizontal = Tok.Gutter).padding(top = Tok.Sp3, bottom = Tok.Sp3)) {
                T(stringResource(Res.string.offline_title), Type.Hero)
                Spacer(Modifier.height(Tok.Sp1))
                T(stringResource(Res.string.offline_no_network), Type.Small, Tok.TextMuted)
            }
        }
        items(kept, key = { it.copyId }) { k ->
            KeptRow(
                k,
                onPlay = { nav.open(Route.Kept(k.copyId)) },
                onRetry = { keep?.ask(titleOf(k), k.quality) },
                onRemove = { keep?.removing = k },
            )
        }
    }
}

private fun titleOf(k: Kept) = KeptTitle(k.itemId, k.title, k.kind, k.seriesId, k.seriesTitle, k.episodeLine, k.image, k.durationMs)

@Composable
private fun KeptRow(k: Kept, onPlay: () -> Unit, onRetry: () -> Unit, onRemove: () -> Unit) {
    val keep = LocalKeep.current
    val base = LocalSession.current.server.orEmpty()
    val ready = k.state == Kept.KEPT
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(enabled = ready, role = Role.Button, onClickLabel = k.title, onClick = onPlay)
            .padding(start = Tok.Gutter, end = Tok.Sp2, top = Tok.Sp2, bottom = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(132.dp).aspectRatio(16f / 9f).clip(Tok.RSm)) {
            Art(artUrl(base, k.image, ArtWidth.Small), Modifier.fillMaxSize(), hueOf(k.kind), key = k.itemId)
            if (ready) {
                Box(Modifier.align(Alignment.Center).background(Tok.Bg.copy(alpha = 0.55f), Tok.RPill).padding(Tok.Sp2)) { Icon(Icons.Play, size = 18.dp) }
                if (k.durationMs > 0 && k.positionMs > 0) {
                    ProgressLine(if (k.completed) 1f else k.positionMs.toFloat() / k.durationMs, Modifier.align(Alignment.BottomStart))
                }
            }
        }
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            if (k.seriesTitle != null) {
                T(k.seriesTitle.orEmpty(), Type.Label, maxLines = 1)
                T(k.episodeLine ?: k.title, Type.Small, Tok.TextSecondary, maxLines = 2)
            } else {
                T(k.title, Type.Label, maxLines = 2)
            }
            Spacer(Modifier.height(2.dp))
            when (k.state) {
                Kept.KEPT -> {
                    val parts = listOfNotNull(
                        k.durationMs.takeIf { it > 0 }?.let { duration(it) },
                        k.sizeBytes.takeIf { it > 0 }?.let { bytes(it) },
                        if (k.completed) stringResource(Res.string.offline_watched) else null,
                    )
                    T(parts.joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
                }
                Kept.PREPARING -> {
                    val p = k.serverProgress
                    T(
                        if (p != null) stringResource(Res.string.offline_preparing_pct, (p * 100).toInt()) else stringResource(Res.string.offline_preparing),
                        Type.Caption, Tok.TextMuted, maxLines = 1,
                    )
                    Spacer(Modifier.height(Tok.Sp1))
                    ProgressLine((p ?: 0.0).toFloat())
                }
                Kept.FETCHING -> {
                    T(stateLine(k), Type.Caption, Tok.TextMuted, maxLines = 2)
                    Spacer(Modifier.height(Tok.Sp1))
                    ProgressLine(if (k.sizeBytes > 0) k.done.toFloat() / k.sizeBytes else 0f)
                }
                else -> {
                    T(stringResource(failureText(k.failure)), Type.Caption, Tok.Danger, maxLines = 2)
                    Spacer(Modifier.height(Tok.Sp1))
                    T(
                        stringResource(Res.string.offline_retry), Type.Label, Tok.Text,
                        Modifier.clip(Tok.RSm).clickable(role = Role.Button, onClick = onRetry).padding(vertical = Tok.Sp1),
                    )
                }
            }
        }
        if (ready && k.path != null) IconButton(Icons.ExternalLink, stringResource(Res.string.offline_open_with), { keep?.open(k) })
        IconButton(Icons.Trash, stringResource(Res.string.offline_remove), onRemove)
    }
}

/** Why a download does not move, in words; null while it moves. */
@Composable
private fun waitingText(waiting: String?): String? = when (waiting) {
    "wifi" -> stringResource(Res.string.offline_wait_wifi)
    "network" -> stringResource(Res.string.offline_wait_network)
    "retry" -> stringResource(Res.string.offline_wait_retry)
    "queued" -> stringResource(Res.string.offline_fetching_start)
    else -> null
}

private fun failureText(code: String?): StringResource = when (code) {
    "gone" -> Res.string.offline_failed_gone
    "fetch_failed" -> Res.string.offline_failed_fetch
    else -> Res.string.offline_failed_conversion
}

/** Asking for a copy: the choice of quality, then a line saying what happened. */
class Keep internal constructor(
    private val ask: (KeptTitle, String) -> Unit,
    private val remove: (Kept) -> Unit,
    private val openWith: (Kept) -> Boolean,
) {
    internal var choosing by mutableStateOf<KeptTitle?>(null)
    internal var removing by mutableStateOf<Kept?>(null)
    internal var managing by mutableStateOf<Kept?>(null)
    internal val notice = Notice()

    /**
     * A touch on a copy: a kept one offers to open it in another app or to remove it; one on its way, to stop it.
     * Asks before removing.
     */
    fun confirmRemove(k: Kept) {
        if (k.state == Kept.KEPT && k.path != null) managing = k else removing = k
    }

    /** Hands a kept copy to another app of the phone: what is downloaded is the person's to play where they like. */
    fun open(k: Kept) {
        if (!openWith(k)) notice.show(noApp)
    }

    internal var noApp = ""

    /** Opens the choice of quality for [t]. */
    fun choose(t: KeptTitle) {
        choosing = t
    }

    fun ask(t: KeptTitle, quality: String) = ask.invoke(t, quality)

    @Composable
    fun Host(modifier: Modifier = Modifier) {
        noApp = stringResource(Res.string.offline_open_none)
        notice.Host(modifier)
        managing?.let { k -> Manage(k, onOpen = { managing = null; open(k) }, onRemove = { managing = null; removing = k }, onDismiss = { managing = null }) }
        choosing?.let { t -> Chooser(t, onPick = { q -> choosing = null; ask(t, q) }, onDismiss = { choosing = null }) }
        removing?.let { k ->
            Confirm(
                stringResource(Res.string.offline_remove_title, k.seriesTitle?.let { s -> "$s · ${k.title}" } ?: k.title),
                stringResource(Res.string.offline_remove_detail), stringResource(Res.string.offline_remove),
                onConfirm = { remove(k) }, onDismiss = { removing = null },
            )
        }
    }
}

@Composable
fun rememberKeep(): Keep {
    val session = LocalSession.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    lateinit var keep: Keep
    keep = remember {
        Keep({ t, quality ->
            val api = session.api
            val token = session.token
            val account = session.accountId
            if (api != null && token != null && account != null) {
                scope.launch {
                    try {
                        session.shelf.keep(api, token, account, t, quality, platform.capabilities(emptySet()))
                        keep.notice.show(getString(Res.string.keep_added))
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        keep.notice.show(errorMessage(e))
                    }
                }
            }
        }, { k -> scope.launch { session.shelf.remove(session.api, k.copyId) } }, { k ->
            val path = k.path
            path != null && platform.keeper.openWith(path, listOfNotNull(k.seriesTitle, k.episodeLine ?: k.title).joinToString(" · "))
        })
    }
    return keep
}

/** A kept copy: open it in another app, or remove it from the phone. */
@Composable
private fun Manage(k: Kept, onOpen: () -> Unit, onRemove: () -> Unit, onDismiss: () -> Unit) {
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
            T(k.seriesTitle?.let { s -> "$s · ${k.episodeLine ?: k.title}" } ?: k.title, Type.Heading, maxLines = 2)
            Spacer(Modifier.height(Tok.Sp2))
            T(
                listOfNotNull(stringResource(Res.string.title_kept), k.sizeBytes.takeIf { it > 0 }?.let { bytes(it) }).joinToString(" · "),
                Type.Body, Tok.TextSecondary,
            )
            Spacer(Modifier.height(Tok.Sp6))
            Button(stringResource(Res.string.offline_open_with), onOpen, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.ExternalLink)
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.offline_remove), onRemove, Modifier.fillMaxWidth(), kind = ButtonKind.Secondary, icon = Icons.Trash)
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.cancel), onDismiss, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        }
    }
}

val LocalKeep = staticCompositionLocalOf<Keep?> { null }

/** The qualities, and what each would weigh for this title: video rate plus stereo AAC. */
@Composable
private fun Chooser(t: KeptTitle, onPick: (String) -> Unit, onDismiss: () -> Unit) {
    SystemBack(enabled = true, onBack = onDismiss)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null, onClick = onDismiss)
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.widthIn(max = 520.dp).fillMaxWidth().padding(Tok.Sp3).background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.padding(Tok.Sp5),
        ) {
            T(stringResource(Res.string.keep_title), Type.Heading)
            Spacer(Modifier.height(Tok.Sp3))
            Option(stringResource(Res.string.keep_original), stringResource(Res.string.keep_original_detail)) { onPick("original") }
            for ((q, label, rate) in listOf(
                Triple("high", Res.string.keep_high, 6_000_000L),
                Triple("medium", Res.string.keep_medium, 3_000_000L),
                Triple("low", Res.string.keep_low, 1_200_000L),
            )) {
                val size = if (t.durationMs > 0) (rate + 160_000L) / 8 * (t.durationMs / 1000) else 0L
                Option(stringResource(label), if (size > 0) stringResource(Res.string.keep_about, bytes(size)) else null) { onPick(q) }
            }
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.cancel), onDismiss, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        }
    }
}

@Composable
private fun Option(label: String, detail: String?, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(Tok.RMd).clickable(role = Role.Button, onClick = onClick)
            .border(1.dp, Tok.BorderSubtle, Tok.RMd).padding(horizontal = Tok.Sp4, vertical = Tok.Sp3),
    ) {
        T(label, Type.Label)
        detail?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 2) }
    }
    Spacer(Modifier.height(Tok.Sp2))
}

/** The copy of [itemId] this account keeps on the device, if any. */
@Composable
fun keptOf(itemId: String): Kept? {
    val session = LocalSession.current
    val all by session.shelf.items.collectAsState()
    return all.lastOrNull { it.itemId == itemId && it.server == session.server && it.account == session.accountId }
}

/** "Télécharger" on a film's page; once asked, where the copy stands, and a touch goes to the offline tab. */
@Composable
fun KeepButton(t: KeptTitle, enabled: Boolean, modifier: Modifier = Modifier) {
    val keep = LocalKeep.current ?: return
    val k = keptOf(t.itemId)
    when {
        k == null || k.state == Kept.FAILED -> Button(stringResource(Res.string.title_keep), { keep.choose(t) }, modifier, icon = Icons.Download, enabled = enabled)
        // Kept, or on its way: a touch offers to remove it.
        k.state == Kept.KEPT -> Button(stringResource(Res.string.title_kept), { keep.confirmRemove(k) }, modifier, kind = ButtonKind.Ghost, icon = Icons.Check)
        else -> Button(stateLine(k), { keep.confirmRemove(k) }, modifier, kind = ButtonKind.Ghost, busy = true)
    }
}

/** The same for an episode's row: an icon. */
@Composable
fun KeepIcon(t: KeptTitle, enabled: Boolean) {
    val keep = LocalKeep.current ?: return
    val k = keptOf(t.itemId)
    when {
        k == null || k.state == Kept.FAILED ->
            if (enabled) IconButton(Icons.Download, stringResource(Res.string.title_keep), { keep.choose(t) })
        k.state == Kept.KEPT -> IconButton(Icons.Check, stringResource(Res.string.title_kept), { keep.confirmRemove(k) })
        else -> Box(Modifier.size(44.dp).clip(Tok.RPill).clickable(role = Role.Button) { keep.confirmRemove(k) }, contentAlignment = Alignment.Center) {
            Spinner(Modifier.size(20.dp))
        }
    }
}
