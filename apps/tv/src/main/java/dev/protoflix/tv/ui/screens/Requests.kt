package dev.protoflix.tv.ui.screens

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.RequestProblem
import dev.protoflix.core.api.RequestTitle
import dev.protoflix.core.api.TitleRequest
import dev.protoflix.core.api.askTitle
import dev.protoflix.core.api.myRequests
import dev.protoflix.core.api.requestProblem
import dev.protoflix.core.api.requestTitle
import dev.protoflix.core.api.searchRequests
import dev.protoflix.core.api.withdrawRequest
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/*
 * « Demandes » on the TV (ADR 0071): from a search, the title the server does not have is asked for with the remote
 * alone, and followed in Ma liste. No note here: a remote is no keyboard; the site and the phone have the field.
 */

@Composable
private fun requestErrorText(e: Throwable): String = when (requestProblem(e)) {
    RequestProblem.Here -> stringResource(R.string.req_e_here)
    RequestProblem.Limit -> stringResource(R.string.req_e_limit)
    RequestProblem.Refused -> stringResource(R.string.req_e_refused)
    RequestProblem.SourceOff -> stringResource(R.string.req_e_source_off)
    RequestProblem.SourceFails -> stringResource(R.string.req_e_source_fails)
    RequestProblem.TooMany -> stringResource(R.string.req_e_too_many)
    RequestProblem.Gone -> stringResource(R.string.req_e_gone)
    RequestProblem.Off -> stringResource(R.string.req_e_off)
    null -> errorText(e)
}

@Composable
private fun stateName(state: String): String = stringResource(
    when (state) {
        "accepted" -> R.string.req_accepted
        "refused" -> R.string.req_refused
        "arrived" -> R.string.req_arrived
        else -> R.string.req_pending
    },
)

private fun stateColor(state: String): Color = when (state) {
    "accepted" -> Tok.Info
    "refused" -> Tok.Danger
    "arrived" -> Tok.Success
    else -> Tok.TextSecondary
}

@Composable
private fun seasonName(n: Int): String = if (n == 0) stringResource(R.string.req_specials) else stringResource(R.string.req_season, n)

/** The titles the server's source knows by [Screen.Ask.query]: OK on one opens what can be asked of it. */
@Composable
fun AskScreen(args: Screen.Ask) {
    val session = LocalSession.current
    val nav = LocalNav.current
    var asked by remember { mutableIntStateOf(0) }
    val loaded by rememberLoad("requests:search:${args.query}:$asked") { session.api!!.searchRequests(args.query) }
    // Kept while the list is read again after an ask: the page does not empty under the panel.
    var shown by remember { mutableStateOf<List<RequestTitle>?>(null) }
    (loaded as? Load.Ready)?.value?.let { shown = it }
    var open by remember { mutableStateOf<RequestTitle?>(null) }
    val list = shown
    Box(Modifier.fillMaxSize().background(Tok.Bg)) {
        when {
            list == null && loaded is Load.Failed -> EmptyState(
                Icons.WifiOff, stringResource(R.string.error_title), requestErrorText((loaded as Load.Failed).error), Modifier.padding(start = Tok.PageStart),
            ) {
                Button(stringResource(R.string.action_retry), icon = Icons.RotateCw, key = "ask:retry", default = true) { dev.protoflix.tv.ui.Reload.again() }
            }
            list == null -> Unit
            list.isEmpty() -> EmptyState(Icons.Search, stringResource(R.string.req_none, args.query), stringResource(R.string.req_none_hint), Modifier.padding(start = Tok.PageStart))
            else -> Column {
                Column(Modifier.padding(start = Tok.PageStart, top = 48.dp, end = 64.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    T(stringResource(R.string.req_found, args.query), Type.H1, maxLines = 1)
                    T(stringResource(R.string.req_pick), Type.Body, Tok.TextMuted)
                }
                LazyVerticalGrid(
                    GridCells.Fixed(6),
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 28.dp, bottom = 64.dp),
                    horizontalArrangement = Arrangement.spacedBy(28.dp),
                    verticalArrangement = Arrangement.spacedBy(24.dp),
                ) {
                    itemsIndexed(list, key = { _, r -> r.id }) { i, r -> AskCard(r, "ask:${r.id}", i == 0) { open = r } }
                }
            }
        }
        open?.let { r ->
            BackHandler { open = null }
            SidePanel { AskPanel(r, onAsked = { asked++ }, onOpen = { id -> open = null; nav.push(Screen.Title(id)) }) }
        }
    }
}

@Composable
private fun AskCard(r: RequestTitle, key: String, default: Boolean, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(Modifier.tvPress(key, default, radius = 14.dp, onClick = onClick).fillMaxWidth().aspectRatio(2f / 3f).clip(Tok.RMd)) {
            Artwork(r.poster_url, r.title, ArtWidth.Small, Modifier.fillMaxSize())
            val said = when {
                r.item_id != null -> stringResource(R.string.req_here)
                r.asked.isNotEmpty() -> stateName(r.asked.first().state)
                else -> null
            }
            if (said != null) T(
                said, Type.Small, Color.White, maxLines = 1,
                modifier = Modifier.align(Alignment.BottomStart).padding(10.dp).clip(Tok.RPill).background(Color.Black.copy(alpha = 0.72f)).padding(horizontal = 14.dp, vertical = 5.dp),
            )
        }
        Column {
            T(r.title, Type.Small, Tok.TextSecondary, maxLines = 1)
            T(listOfNotNull(r.year?.toString(), stringResource(if (r.kind == "series") R.string.req_series else R.string.req_movie)).joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
        }
    }
}

/** What can still be asked of a title: the film, the whole series, or a season the server does not have. */
@Composable
private fun AskPanel(r: RequestTitle, onAsked: () -> Unit, onOpen: (String) -> Unit) {
    val api = LocalSession.current.api!!
    val scope = rememberCoroutineScope()
    val first = remember { FocusRequester() }
    var title by remember { mutableStateOf<RequestTitle?>(null) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var busy by remember { mutableStateOf(false) }
    var sent by remember { mutableStateOf(false) }
    LaunchedEffect(r.id) {
        try {
            title = api.requestTitle(r.id)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e
        }
    }
    // Something of the panel always holds the focus: what there is to press, else the panel itself.
    LaunchedEffect(title, error, sent) { runCatching { first.requestFocus() } }

    fun ask(season: Int?) {
        if (busy) return
        busy = true
        error = null
        scope.launch {
            try {
                api.askTitle(r.id, season)
                sent = true
                onAsked()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e
            } finally {
                busy = false
            }
        }
    }

    val d = title
    val seasons = if (d != null && !sent) d.freeSeasons else emptyList()
    val whole = d != null && !sent && d.wholeFree
    val page = d?.item_id
    Column(Modifier.then(if (page == null && !whole && seasons.isEmpty()) Modifier.focusRequester(first).focusable() else Modifier), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        T(r.title, Type.H2, maxLines = 2)
        T(listOfNotNull(r.year?.toString(), stringResource(if (r.kind == "series") R.string.req_series else R.string.req_movie)).joinToString(" · "), Type.Small, Tok.TextMuted)
        when {
            sent -> T(stringResource(R.string.req_sent), Type.Body, Tok.Success)
            d != null -> {
                if (d.overview.isNotBlank()) T(d.overview, Type.Small, Tok.TextSecondary, maxLines = 5)
                when {
                    whole || seasons.isNotEmpty() -> T(stringResource(R.string.req_text), Type.Small, Tok.TextMuted)
                    d.kind == "movie" && d.item_id != null -> T(stringResource(R.string.req_here), Type.Body)
                    else -> T(stringResource(R.string.req_nothing), Type.Body)
                }
            }
        }
        error?.let { T(requestErrorText(it), Type.Body, Tok.Danger) }
        // Not a lazy list: the first button must be there when the focus is asked for.
        Column(Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState()).padding(horizontal = 6.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (page != null) Button(stringResource(R.string.req_open), Modifier.focusRequester(first), icon = Icons.Info) { onOpen(page) }
            if (whole) Button(
                stringResource(if (r.kind == "series") R.string.req_whole else R.string.req_send), Modifier.focusRequester(first),
                icon = Icons.Hand, kind = ButtonKind.Contrast,
            ) { ask(null) }
            seasons.forEachIndexed { i, s ->
                Button(
                    listOfNotNull(seasonName(s.number), s.year?.toString()).joinToString(" · "),
                    if (i == 0 && !whole && page == null) Modifier.focusRequester(first) else Modifier,
                ) { ask(s.number) }
            }
        }
    }
}

/** Ma liste › Mes demandes: what became of each. [changed] counts what was taken out, to read again. */
@Composable
internal fun MyRequestsList(changed: Int, onOpen: (TitleRequest) -> Unit) {
    val session = LocalSession.current
    val loaded by rememberLoad("requests:mine:$changed", TITLES_REFRESH_MS) { session.api!!.myRequests().items }
    var shown by remember { mutableStateOf<List<TitleRequest>?>(null) }
    (loaded as? Load.Ready)?.value?.let { shown = it }
    val list = shown
    when {
        list == null && loaded is Load.Failed -> ErrorPage((loaded as Load.Failed).error)
        list == null -> Unit
        list.isEmpty() -> EmptyState(Icons.Hand, stringResource(R.string.req_mine_empty), stringResource(R.string.req_mine_empty_text), Modifier.padding(start = Tok.PageStart))
        else -> LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 24.dp, bottom = 64.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            itemsIndexed(list, key = { _, r -> r.id }) { i, r -> RequestRow(r, i == 0) { onOpen(r) } }
        }
    }
}

@Composable
private fun about(r: TitleRequest): String = listOfNotNull(
    r.year?.toString(),
    r.season?.let { seasonName(it) } ?: stringResource(if (r.kind == "series") R.string.req_whole else R.string.req_movie),
).joinToString(" · ")

@Composable
private fun RequestRow(r: TitleRequest, default: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().tvPress("request:${r.id}", default, radius = 14.dp, grow = 1.01f, onClick = onClick).clip(Tok.RMd).background(Tok.Surface2).padding(18.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(26.dp),
    ) {
        Artwork(r.poster_url, r.title, ArtWidth.Small, Modifier.width(84.dp).aspectRatio(2f / 3f).clip(Tok.RSm))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            T(r.title, Type.Title, maxLines = 1)
            T(about(r), Type.Small, Tok.TextMuted, maxLines = 1)
            if (r.reason.isNotBlank()) T(stringResource(R.string.req_reason, r.reason), Type.Small, Tok.TextSecondary, maxLines = 1)
        }
        T(stateName(r.state), Type.Label, stateColor(r.state), maxLines = 1)
    }
}

/** One of them: its answer in full, the way to its page once it arrived, and out of the list. */
@Composable
internal fun RequestPanel(r: TitleRequest, onGone: () -> Unit, onOpen: (String) -> Unit) {
    val api = LocalSession.current.api!!
    val scope = rememberCoroutineScope()
    val first = remember { FocusRequester() }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    val page = r.item_id
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        T(r.title, Type.H2, maxLines = 2)
        T(about(r), Type.Small, Tok.TextMuted)
        T(stateName(r.state), Type.Title, stateColor(r.state))
        if (r.reason.isNotBlank()) T(stringResource(R.string.req_reason, r.reason), Type.Body, Tok.TextSecondary)
        error?.let { T(requestErrorText(it), Type.Body, Tok.Danger) }
        if (page != null) Button(stringResource(R.string.req_open), Modifier.focusRequester(first), icon = Icons.Info, kind = ButtonKind.Contrast) { onOpen(page) }
        Button(stringResource(if (r.open) R.string.req_withdraw else R.string.req_forget), if (page == null) Modifier.focusRequester(first) else Modifier, icon = Icons.X) {
            if (!busy) {
                busy = true
                scope.launch {
                    try {
                        api.withdrawRequest(r.id)
                        onGone()
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        error = e
                        busy = false
                    }
                }
            }
        }
    }
}
