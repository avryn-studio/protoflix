package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.REQUESTS_MODULE
import dev.protoflix.core.api.REQUEST_NOTE_MAX
import dev.protoflix.core.api.RequestProblem
import dev.protoflix.core.api.RequestTitle
import dev.protoflix.core.api.TitleRequest
import dev.protoflix.core.api.askTitle
import dev.protoflix.core.api.myRequests
import dev.protoflix.core.api.requestProblem
import dev.protoflix.core.api.requestTitle
import dev.protoflix.core.api.searchRequests
import dev.protoflix.core.api.withdrawRequest
import dev.protoflix.mobile.res.*
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.errorRes
import dev.protoflix.mobile.ui.keyboardPadding
import dev.protoflix.mobile.ui.press
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/*
 * « Demandes » on the phone (ADR 0071), as the web's /demandes: look for a title the server does not have, ask for it
 * with a note, and follow what became of it.
 */

/** Whether the server takes requests: read once a page needs it, false until known and on an older server. */
@Composable
fun rememberRequestsOn(): Boolean {
    val api = LocalSession.current.api
    var on by remember(api) { mutableStateOf(false) }
    LaunchedEffect(api) {
        if (api == null) return@LaunchedEffect
        try {
            on = REQUESTS_MODULE in api.modules()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
        }
    }
    return on
}

internal fun requestErrorRes(e: Throwable): StringResource = when (requestProblem(e)) {
    RequestProblem.Here -> Res.string.req_e_here
    RequestProblem.Limit -> Res.string.req_e_limit
    RequestProblem.Refused -> Res.string.req_e_refused
    RequestProblem.SourceOff -> Res.string.req_e_source_off
    RequestProblem.SourceFails -> Res.string.req_e_source_fails
    RequestProblem.TooMany -> Res.string.req_e_too_many
    RequestProblem.Gone -> Res.string.req_e_gone
    RequestProblem.Off -> Res.string.req_e_off
    null -> errorRes(e)
}

private fun stateRes(state: String): StringResource = when (state) {
    "accepted" -> Res.string.req_accepted
    "refused" -> Res.string.req_refused
    "arrived" -> Res.string.req_arrived
    else -> Res.string.req_pending
}

private fun stateColor(state: String): Color = when (state) {
    "accepted" -> Tok.Info
    "refused" -> Tok.Danger
    "arrived" -> Tok.Success
    else -> Tok.TextSecondary
}

@Composable
private fun seasonName(n: Int): String = if (n == 0) stringResource(Res.string.req_specials) else stringResource(Res.string.req_season, n)

@Composable
private fun kindName(kind: String): String = stringResource(if (kind == "series") Res.string.req_series else Res.string.req_movie)

@Composable
fun RequestsScreen(prefill: String) {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val notice = remember { Notice() }
    var query by rememberSaveable { mutableStateOf(prefill) }
    var settled by rememberSaveable { mutableStateOf(prefill.trim()) }
    var found by remember { mutableStateOf<List<RequestTitle>?>(null) }
    var failed by remember { mutableStateOf<Throwable?>(null) }
    var mine by remember { mutableStateOf<List<TitleRequest>?>(null) }
    var mineFailed by remember { mutableStateOf<Throwable?>(null) }
    var again by remember { mutableStateOf(0) }
    var asking by remember { mutableStateOf<RequestTitle?>(null) }
    var leaving by remember { mutableStateOf<TitleRequest?>(null) }

    // Each search asks the server's source of titles: only once typing stops.
    LaunchedEffect(query) {
        delay(450)
        settled = query.trim()
    }
    LaunchedEffect(settled, again) {
        failed = null
        if (settled.isEmpty()) {
            found = null
            return@LaunchedEffect
        }
        if (again == 0) found = null
        try {
            found = api.searchRequests(settled)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            found = null
            failed = e
        }
    }
    LaunchedEffect(again) {
        try {
            mine = api.myRequests().items
            mineFailed = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (mine == null) mineFailed = e
        }
    }

    fun remove(r: TitleRequest) {
        scope.launch {
            try {
                api.withdrawRequest(r.id)
                again++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice.show(getString(requestErrorRes(e)))
            }
        }
    }

    Box(Modifier.fillMaxSize()) {
        LazyColumn(
            Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars),
            contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp10 + Tok.Sp10),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp3),
        ) {
            item(key = "head") {
                Column(Modifier.fillMaxWidth().padding(top = 56.dp, bottom = Tok.Sp2)) {
                    T(stringResource(Res.string.req_title), Type.Display)
                    Spacer(Modifier.height(Tok.Sp4))
                    Field(
                        "", query, { query = it.take(200) }, placeholder = stringResource(Res.string.req_search), ime = ImeAction.Search,
                        leading = Icons.Search, onClear = { query = "" }, clearLabel = stringResource(Res.string.search_clear),
                    )
                }
            }
            if (settled.isNotEmpty()) {
                val list = found
                val error = failed
                when {
                    error != null -> item(key = "failed") {
                        Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp4), horizontalAlignment = Alignment.CenterHorizontally) {
                            T(stringResource(requestErrorRes(error)), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
                            Spacer(Modifier.height(Tok.Sp4))
                            Button(stringResource(Res.string.retry), { again++ }, icon = Icons.RotateCw)
                        }
                    }
                    list == null -> item(key = "wait") { Box(Modifier.fillMaxWidth().padding(Tok.Sp6), contentAlignment = Alignment.Center) { Spinner() } }
                    list.isEmpty() -> item(key = "none") {
                        Column(Modifier.padding(vertical = Tok.Sp4)) {
                            T(stringResource(Res.string.req_none, settled), Type.Heading)
                            T(stringResource(Res.string.req_none_hint), Type.Body, Tok.TextMuted, Modifier.padding(top = Tok.Sp1))
                        }
                    }
                    else -> items(list, key = { "f:" + it.id }) { r -> FoundRow(r) { asking = r } }
                }
            }
            item(key = "mine") { T(stringResource(Res.string.req_mine), Type.Section, modifier = Modifier.padding(top = Tok.Sp6, start = 2.dp)) }
            val list = mine
            val error = mineFailed
            when {
                list == null && error != null -> item(key = "mine-failed") { Failure(error, { again++ }) }
                list == null -> item(key = "mine-wait") { Box(Modifier.fillMaxWidth().padding(Tok.Sp6), contentAlignment = Alignment.Center) { Spinner() } }
                list.isEmpty() -> item(key = "mine-none") {
                    Column {
                        T(stringResource(Res.string.req_mine_empty), Type.Label)
                        T(stringResource(Res.string.req_mine_empty_text), Type.Body, Tok.TextMuted, Modifier.padding(top = Tok.Sp1))
                    }
                }
                else -> items(list, key = { "m:" + it.id }) { r -> MyRow(r) { if (r.open) leaving = r else remove(r) } }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
        notice.Host(Modifier.align(Alignment.BottomCenter))
        asking?.let { r ->
            BottomSheet({ asking = null }) {
                AskForm(api, r) {
                    asking = null
                    again++
                    scope.launch { notice.show(getString(Res.string.req_sent)) }
                }
            }
        }
        leaving?.let { r ->
            Confirm(
                stringResource(Res.string.req_withdraw), stringResource(Res.string.req_withdraw_text, r.title), stringResource(Res.string.req_withdraw),
                onConfirm = { remove(r) }, onDismiss = { leaving = null },
            )
        }
    }
}

@Composable
private fun Line(title: String, poster: String?, meta: String, end: @Composable () -> Unit = {}, more: @Composable () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    Row(
        Modifier.fillMaxWidth().background(Tok.Surface1, Tok.RXl).border(1.dp, Tok.BorderSubtle, Tok.RXl).padding(Tok.Sp3),
        horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
    ) {
        Art(artUrl(base, poster, ArtWidth.Small), Modifier.size(width = 64.dp, height = 96.dp).clip(Tok.RMd), key = title)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(Tok.Sp1)) {
            T(title, Type.Label, maxLines = 2)
            T(meta, Type.Small, Tok.TextMuted, maxLines = 2)
            more()
        }
        end()
    }
}

@Composable
private fun FoundRow(r: RequestTitle, onAsk: () -> Unit) {
    val nav = LocalNav.current
    Line(r.title, r.poster_url, listOfNotNull(r.year?.toString(), kindName(r.kind)).joinToString(" · ")) {
        val page = r.item_id
        val whole = r.askedWhole
        if (page != null) T(stringResource(Res.string.req_here), Type.Small, Tok.TextSecondary)
        else if (whole != null) State(whole.state)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            if (page != null) Button(stringResource(Res.string.req_open), { nav.open(Route.Title(page)) })
            // A film once; a series season by season, also when it is here in part.
            if (whole == null && (page == null || r.kind == "series")) {
                Button(stringResource(if (page == null) Res.string.req_ask else Res.string.req_ask_season), onAsk, kind = if (page == null) ButtonKind.Contrast else ButtonKind.Secondary)
            }
        }
    }
}

@Composable
private fun State(state: String) {
    T(stringResource(stateRes(state)), Type.Label, stateColor(state))
}

@Composable
private fun MyRow(r: TitleRequest, onRemove: () -> Unit) {
    val nav = LocalNav.current
    val part = r.season?.let { seasonName(it) } ?: if (r.kind == "series") stringResource(Res.string.req_whole) else kindName(r.kind)
    val out = stringResource(if (r.open) Res.string.req_withdraw else Res.string.req_forget)
    Line(
        r.title, r.poster_url, listOfNotNull(r.year?.toString(), part).joinToString(" · "),
        end = { IconButton(Icons.X, "$out : ${r.title}", onRemove) },
    ) {
        State(r.state)
        if (r.reason.isNotBlank()) T(stringResource(Res.string.req_reason, r.reason), Type.Small, Tok.TextSecondary)
        if (r.note.isNotBlank()) T(stringResource(Res.string.req_your_note, r.note), Type.Small, Tok.TextMuted)
        r.item_id?.let { id -> Button(stringResource(Res.string.req_open), { nav.open(Route.Title(id)) }, kind = ButtonKind.Contrast) }
    }
}

/** What is asked of [r]: the film, the whole series or a season, and a note. */
@Composable
private fun AskForm(api: Api, r: RequestTitle, onSent: () -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf<RequestTitle?>(null) }
    var whole by remember { mutableStateOf(true) }
    var season by remember { mutableStateOf<Int?>(null) }
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    LaunchedEffect(r.id) {
        try {
            val d = api.requestTitle(r.id)
            whole = d.wholeFree
            if (!whole) season = d.freeSeasons.firstOrNull { it.number > 0 }?.number
            title = d
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e
        }
    }
    val d = title
    Column(Modifier.keyboardPadding().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
        Column {
            T(r.title, Type.Heading, maxLines = 2)
            T(stringResource(Res.string.req_text), Type.Small, Tok.TextMuted, Modifier.padding(top = Tok.Sp1))
        }
        val can = d != null && (d.wholeFree || (d.kind == "series" && d.freeSeasons.isNotEmpty()))
        when {
            d == null && error == null -> Box(Modifier.fillMaxWidth().padding(Tok.Sp4), contentAlignment = Alignment.Center) { Spinner() }
            d != null && !can -> T(stringResource(Res.string.req_nothing), Type.Body)
            d != null -> {
                if (d.kind == "series") {
                    T(stringResource(Res.string.req_choose), Type.Label, Tok.TextSecondary)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                        if (d.wholeFree) Pick(stringResource(Res.string.req_whole), whole) { whole = true; season = null }
                        d.freeSeasons.forEach { s -> Pick(seasonName(s.number), !whole && season == s.number) { whole = false; season = s.number } }
                    }
                }
                Field(stringResource(Res.string.req_note), note, { note = it.take(REQUEST_NOTE_MAX) }, ime = ImeAction.Done)
            }
        }
        error?.let { T(stringResource(requestErrorRes(it)), Type.Body, Tok.Danger) }
        if (can) Button(
            stringResource(Res.string.req_send),
            {
                busy = true
                error = null
                scope.launch {
                    try {
                        api.askTitle(r.id, if (whole) null else season, note.trim())
                        onSent()
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        error = e
                        busy = false
                    }
                }
            },
            Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Hand, busy = busy, enabled = whole || season != null,
        )
    }
}

@Composable
private fun Pick(label: String, on: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.heightIn(min = 44.dp).clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface2)
            .press(label, role = Role.RadioButton, onClick = onClick).semantics { selected = on }.padding(horizontal = Tok.Sp4),
        contentAlignment = Alignment.Center,
    ) { T(label, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary, maxLines = 1) }
}

/** From the catalogue's search: the title looked for is not there, it can be asked for. */
@Composable
internal fun AskLink(query: String, modifier: Modifier = Modifier) {
    val nav = LocalNav.current
    Column(modifier.fillMaxWidth().padding(vertical = Tok.Sp3), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        T(stringResource(Res.string.req_not_listed), Type.Body, Tok.TextMuted)
        Button(stringResource(Res.string.req_ask_this), { nav.open(Route.Requests(query)) }, icon = Icons.Hand)
    }
}
