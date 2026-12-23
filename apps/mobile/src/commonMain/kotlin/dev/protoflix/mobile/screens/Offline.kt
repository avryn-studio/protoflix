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
import dev.protoflix.mobile.Settings
import dev.protoflix.mobile.res.keep_always
import dev.protoflix.mobile.res.keep_always_detail
import dev.protoflix.mobile.res.keep_ask
import dev.protoflix.mobile.res.keep_settings
import dev.protoflix.mobile.res.keep_settings_lead
import dev.protoflix.mobile.res.keep_title_many
import dev.protoflix.mobile.res.keep_wifi_only
import dev.protoflix.mobile.res.keep_wifi_only_lead
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.offset
import androidx.compose.ui.graphics.Color
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.keep_at_most
import dev.protoflix.mobile.res.keep_added
import dev.protoflix.mobile.res.keep_high
import dev.protoflix.mobile.res.keep_low
import dev.protoflix.mobile.res.keep_medium
import dev.protoflix.mobile.res.keep_original
import dev.protoflix.mobile.res.keep_original_detail
import dev.protoflix.mobile.res.keep_original_size
import dev.protoflix.mobile.res.keep_title
import dev.protoflix.mobile.res.offline_failed_conversion
import dev.protoflix.mobile.res.offline_failed_fetch
import dev.protoflix.mobile.res.offline_failed_gone
import dev.protoflix.mobile.res.offline_fetching
import dev.protoflix.mobile.res.offline_fetching_start
import dev.protoflix.mobile.res.offline_wait_network
import dev.protoflix.mobile.res.offline_wait_retry
import dev.protoflix.mobile.res.offline_wait_wifi
import dev.protoflix.mobile.res.offline_wait_wifi_only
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
    "wifi_only" -> stringResource(Res.string.offline_wait_wifi_only)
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
    /** The quality chosen once for all; null: asked each time. */
    private val choices: OfflineChoices? = null,
) {
    /** The titles waiting for a quality: one, or a season's episodes. */
    internal var choosing by mutableStateOf<List<KeptTitle>>(emptyList())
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

    /** Opens the choice of quality for [t], or keeps it at once in the quality chosen for all. */
    fun choose(t: KeptTitle) = chooseAll(listOf(t))

    /** The same for several titles, one choice for all: a season's episodes. */
    fun chooseAll(titles: List<KeptTitle>) {
        if (titles.isEmpty()) return
        val q = choices?.quality
        if (q != null) titles.forEach { ask(it, q) } else choosing = titles
    }

    internal fun picked(quality: String, always: Boolean) {
        val titles = choosing
        choosing = emptyList()
        if (always) choices?.quality = quality
        titles.forEach { ask(it, quality) }
    }

    fun ask(t: KeptTitle, quality: String) = ask.invoke(t, quality)

    @Composable
    fun Host(modifier: Modifier = Modifier) {
        noApp = stringResource(Res.string.offline_open_none)
        notice.Host(modifier)
        managing?.let { k -> Manage(k, onOpen = { managing = null; open(k) }, onRemove = { managing = null; removing = k }, onDismiss = { managing = null }) }
        if (choosing.isNotEmpty()) Chooser(choosing, canRemember = choices != null, onPick = ::picked, onDismiss = { choosing = emptyList() })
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
        }, OfflineChoices(platform.settings))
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

/**
 * The qualities, and what each would weigh at most for these titles: the server holds a conversion to its rate, sound
 * included. The original shows the file's own size.
 */
@Composable
private fun Chooser(titles: List<KeptTitle>, canRemember: Boolean, onPick: (String, Boolean) -> Unit, onDismiss: () -> Unit) {
    SystemBack(enabled = true, onBack = onDismiss)
    var always by remember { mutableStateOf(false) }
    val durationMs = titles.sumOf { it.durationMs }
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null, onClick = onDismiss)
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.widthIn(max = 520.dp).fillMaxWidth().padding(Tok.Sp3).background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.padding(Tok.Sp5),
        ) {
            T(if (titles.size > 1) stringResource(Res.string.keep_title_many, titles.size) else stringResource(Res.string.keep_title), Type.Heading)
            Spacer(Modifier.height(Tok.Sp3))
            val original = originalSize(titles)
            val originalDetail = stringResource(Res.string.keep_original_detail)
            Option(
                stringResource(Res.string.keep_original),
                if (original > 0) stringResource(Res.string.keep_original_size, bytes(original)) + " " + originalDetail else originalDetail,
            ) { onPick("original", always) }
            for ((q, label) in QualityLabels.drop(1)) {
                val size = sizeOf(q, durationMs)
                Option(stringResource(label), if (size > 0) stringResource(Res.string.keep_at_most, bytes(size)) else null) { onPick(q, always) }
            }
            if (canRemember) {
                Toggle(stringResource(Res.string.keep_always), stringResource(Res.string.keep_always_detail), always) { always = it }
            }
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.cancel), onDismiss, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        }
    }
}

/** The qualities in the order they are offered, with their names. */
private val QualityLabels = listOf(
    "original" to Res.string.keep_original,
    "high" to Res.string.keep_high,
    "medium" to Res.string.keep_medium,
    "low" to Res.string.keep_low,
)

/**
 * The most a copy of [durationMs] weighs at [quality]: the server caps the video at the quality's rate and the sound at
 * 128 kb/s stereo AAC; the 32 kb/s left over covers the MP4 header. 0 for the original, whose size is the file's.
 */
internal fun sizeOf(quality: String, durationMs: Long): Long {
    val rate = OfflineChoices.RATES[quality] ?: return 0
    return if (durationMs > 0) (rate + 160_000L) / 8 * (durationMs / 1000) else 0
}

/** The original files' size for these titles, added up; 0 when one of them is unknown (an episode list has none). */
internal fun originalSize(titles: List<KeptTitle>): Long =
    if (titles.isEmpty() || titles.any { it.originalBytes <= 0 }) 0 else titles.sumOf { it.originalBytes }

/**
 * What this person chose for copies, kept on this device and not on the account: another phone has other room and
 * another plan. Read when a copy is asked, so a change applies to the next one.
 */
class OfflineChoices(private val settings: Settings) {
    /** The quality every copy takes without asking; null: asked each time. */
    var quality: String?
        get() = settings[QUALITY]?.takeIf { it in QUALITIES }
        set(value) {
            settings[QUALITY] = value?.takeIf { it in QUALITIES }
        }

    /** Copies wait for a network that is not metered (Wi-Fi, Ethernet) before they download. */
    var wifiOnly: Boolean
        get() = settings[WIFI_ONLY] == "1"
        set(value) {
            settings[WIFI_ONLY] = if (value) "1" else null
        }

    companion object {
        const val QUALITY = "offline.quality"
        const val WIFI_ONLY = "offline.wifi_only"

        /** The server's qualities (offline.Qualities); "original" is the file as it is. */
        val QUALITIES = listOf("original", "high", "medium", "low")

        /** Video rate of each conversion, as the server makes it. */
        val RATES = mapOf("high" to 6_000_000L, "medium" to 3_000_000L, "low" to 1_200_000L)
    }
}

/** The copies' choices in the account panel: the quality for all, and Wi-Fi only. */
@Composable
fun OfflineSettings() {
    val session = LocalSession.current
    if (session.account?.mayKeep != true) return
    val platform = LocalPlatform.current
    val choices = remember(platform) { OfflineChoices(platform.settings) }
    var quality by remember { mutableStateOf(choices.quality) }
    var wifi by remember { mutableStateOf(choices.wifiOnly) }
    Spacer(Modifier.height(Tok.Sp4))
    T(stringResource(Res.string.keep_settings), Type.Caption, Tok.TextDim)
    T(stringResource(Res.string.keep_settings_lead), Type.Caption, Tok.TextMuted)
    Spacer(Modifier.height(Tok.Sp2))
    LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        items(listOf<Pair<String?, StringResource>>(null to Res.string.keep_ask) + QualityLabels) { (q, label) ->
            val on = quality == q
            T(
                stringResource(label), Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                Modifier.clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface2)
                    .clickable(enabled = !on, role = Role.RadioButton) { choices.quality = q; quality = choices.quality }
                    .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                maxLines = 1,
            )
        }
    }
    Toggle(stringResource(Res.string.keep_wifi_only), stringResource(Res.string.keep_wifi_only_lead), wifi) { choices.wifiOnly = it; wifi = it }
}

/** A line with a switch drawn as the house's pills: white when on. */
@Composable
internal fun Toggle(label: String, lead: String, on: Boolean, onChange: (Boolean) -> Unit) {
    Spacer(Modifier.height(Tok.Sp3))
    Row(
        Modifier.fillMaxWidth().clip(Tok.RLg).clickable(role = Role.Switch, onClickLabel = label) { onChange(!on) }.padding(vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            T(label, Type.Label)
            T(lead, Type.Caption, Tok.TextMuted)
        }
        Spacer(Modifier.width(Tok.Sp3))
        val knob by animateFloatAsState(if (on) 1f else 0f, tween(Motion.Fast, easing = Motion.Cine), label = "toggle")
        Box(Modifier.size(width = 46.dp, height = 28.dp).clip(Tok.RPill).background(if (on) Color.White else Tok.Surface3).padding(3.dp)) {
            Box(Modifier.offset(x = 18.dp * knob).size(22.dp).background(if (on) Color.Black else Tok.TextSecondary, Tok.RPill))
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
