package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.MatchCandidate
import dev.protoflix.core.api.ReviewEntry
import dev.protoflix.core.api.catalogReview
import dev.protoflix.core.api.leaveAsIs
import dev.protoflix.core.api.matchItem
import dev.protoflix.core.api.searchProvider
import dev.protoflix.core.api.tmdbId
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.identify_candidates
import dev.protoflix.mobile.res.identify_choose
import dev.protoflix.mobile.res.identify_from_file
import dev.protoflix.mobile.res.identify_kind_movie
import dev.protoflix.mobile.res.identify_kind_series
import dev.protoflix.mobile.res.identify_kind_title
import dev.protoflix.mobile.res.identify_lead
import dev.protoflix.mobile.res.identify_leave
import dev.protoflix.mobile.res.identify_leave_hint
import dev.protoflix.mobile.res.identify_left
import dev.protoflix.mobile.res.identify_match_tmdb
import dev.protoflix.mobile.res.identify_matched
import dev.protoflix.mobile.res.identify_no_candidates
import dev.protoflix.mobile.res.identify_not_found
import dev.protoflix.mobile.res.identify_nothing
import dev.protoflix.mobile.res.identify_nothing_text
import dev.protoflix.mobile.res.identify_search
import dev.protoflix.mobile.res.identify_search_placeholder
import dev.protoflix.mobile.res.identify_title
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.keyboardPadding
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/*
 * The titles the server matched below its confidence threshold, each with its candidates (the web's
 * /admin/identifier). Nothing is applied without the admin: choose a candidate, search the provider (or paste a TMDB
 * id or address), or leave the title as it is. A decision takes the title out at once; it comes back if refused.
 */

@Composable
fun IdentifyScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val notice = remember { Notice() }
    var list by remember { mutableStateOf<List<ReviewEntry>?>(null) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableStateOf(0) }

    LaunchedEffect(attempt) {
        error = null
        try {
            list = api.catalogReview()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (list == null) error = e
        }
    }

    Box(Modifier.fillMaxSize()) {
        val all = list
        LazyColumn(
            // Above the keyboard: the search field stays in sight while typing.
            Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars).keyboardPadding(),
            contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp10 + Tok.Sp10),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp4),
        ) {
            item(key = "head") {
                Column(Modifier.fillMaxWidth().padding(top = 56.dp, bottom = Tok.Sp2)) {
                    T(stringResource(Res.string.identify_title), Type.Display)
                    Spacer(Modifier.height(Tok.Sp2))
                    T(stringResource(Res.string.identify_lead), Type.Body, Tok.TextMuted)
                }
            }
            when {
                all == null && error != null -> item(key = "failed") { Failure(error!!, { attempt++ }) }
                all == null -> item(key = "wait") { Box(Modifier.fillMaxWidth().height(200.dp)) { CenteredSpinner() } }
                all.isEmpty() -> item(key = "none") { NothingLeft() }
                else -> items(all, key = { it.item.id }) { e ->
                    val i = all.indexOf(e)
                    Box(Modifier.animateItem().rise(i.coerceAtMost(8))) {
                        Entry(e, onDecided = { list = list.orEmpty().filter { it.item.id != e.item.id } }, notice = notice)
                    }
                }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
        notice.Host(Modifier.align(Alignment.BottomCenter))
    }
}

@Composable
private fun Entry(e: ReviewEntry, onDecided: () -> Unit, notice: Notice) {
    val session = LocalSession.current
    val api = session.api ?: return
    val base = session.server.orEmpty()
    val scope = rememberCoroutineScope()
    val it = e.item
    var busy by remember { mutableStateOf<String?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }

    // The title stays, its button turning, until the server answers: then it leaves, or the reason shows under it.
    fun decide(key: String, run: suspend () -> Unit, done: suspend () -> String) {
        if (busy != null) return
        busy = key; failed = null
        scope.launch {
            try {
                run()
                onDecided()
                notice.show(done())
            } catch (x: CancellationException) {
                throw x
            } catch (x: Exception) {
                failed = errorMessage(x)
                busy = null
            }
        }
    }
    val choose: (MatchCandidate) -> Unit = { c ->
        val label = c.title + (c.year?.let { y -> " ($y)" } ?: "")
        decide(c.external_id, { api.matchItem(it.id, c.provider, c.external_id) }) { getString(Res.string.identify_matched, it.title, label) }
    }

    Column(Modifier.fillMaxWidth().clip(Tok.RLg).background(Tok.Surface1).padding(Tok.Sp4)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Art(artUrl(base, it.poster?.url, 360), Modifier.width(56.dp).height(84.dp).clip(Tok.RMd), hueOf(it.kind), key = it.id)
            Spacer(Modifier.width(Tok.Sp4))
            Column(Modifier.weight(1f)) {
                val kind = stringResource(
                    when (it.kind) {
                        "movie" -> Res.string.identify_kind_movie
                        "series" -> Res.string.identify_kind_series
                        else -> Res.string.identify_kind_title
                    },
                )
                T(stringResource(Res.string.identify_from_file, kind), Type.Caption, Tok.TextMuted)
                T(it.title, Type.Heading, maxLines = 2)
                it.year?.let { y -> T(y.toString(), Type.Small, Tok.TextSecondary) }
            }
        }
        Spacer(Modifier.height(Tok.Sp5))
        T(stringResource(if (e.candidates.isEmpty()) Res.string.identify_no_candidates else Res.string.identify_candidates), Type.Caption, Tok.TextMuted)
        if (e.candidates.isNotEmpty()) {
            Spacer(Modifier.height(Tok.Sp2))
            e.candidates.forEach { c -> Candidate(c, base, busy, onChoose = { choose(c) }) }
        }
        Spacer(Modifier.height(Tok.Sp3))
        Searcher(series = it.kind == "series", busy = busy, base = base, onChoose = choose)
        failed?.let { m ->
            Spacer(Modifier.height(Tok.Sp2))
            T(m, Type.Small, Tok.Danger)
        }
        Spacer(Modifier.height(Tok.Sp3))
        Button(
            stringResource(Res.string.identify_leave), {
                decide("leave", { api.leaveAsIs(it.id) }) { getString(Res.string.identify_left, it.title) }
            },
            kind = ButtonKind.Ghost, enabled = busy == null, busy = busy == "leave",
        )
        T(stringResource(Res.string.identify_leave_hint), Type.Caption, Tok.TextMuted, Modifier.padding(horizontal = Tok.Sp2))
    }
}

/** Another record: a search of the provider, or a TMDB id or address pasted as it is. */
@Composable
private fun Searcher(series: Boolean, busy: String?, base: String, onChoose: (MatchCandidate) -> Unit) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var q by remember { mutableStateOf("") }
    var found by remember { mutableStateOf<Pair<String, List<MatchCandidate>>?>(null) }
    var searching by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf<String?>(null) }
    val pasted = tmdbId(q)
    val keyboard = LocalSoftwareKeyboardController.current

    val search: () -> Unit = search@{
        val query = q.trim()
        if (query.isEmpty() || busy != null || searching) return@search
        keyboard?.hide()
        if (pasted != null) {
            onChoose(MatchCandidate("tmdb", pasted, "TMDB $pasted", score = 1.0))
            return@search
        }
        searching = true; failed = null
        scope.launch {
            try {
                found = query to api.searchProvider(query, series)
            } catch (x: CancellationException) {
                throw x
            } catch (x: Exception) {
                failed = errorMessage(x)
            }
            searching = false
        }
    }

    Field(
        stringResource(Res.string.identify_search_placeholder), q, { q = it; failed = null },
        ime = ImeAction.Search, onDone = search, error = failed,
    )
    Spacer(Modifier.height(Tok.Sp2))
    Button(
        if (pasted != null) stringResource(Res.string.identify_match_tmdb, pasted) else stringResource(Res.string.identify_search), search,
        Modifier.fillMaxWidth(), icon = Icons.Search, enabled = q.isNotBlank() && busy == null, busy = searching || (pasted != null && busy == pasted),
    )
    found?.let { (query, items) ->
        Spacer(Modifier.height(Tok.Sp3))
        if (items.isEmpty()) T(stringResource(Res.string.identify_not_found, query), Type.Small, Tok.TextMuted)
        else items.forEach { c -> Candidate(c, base, busy, onChoose = { onChoose(c) }) }
    }
}

@Composable
private fun Candidate(c: MatchCandidate, base: String, busy: String?, onChoose: () -> Unit) {
    val pct = (c.score * 100).toInt().coerceIn(0, 100)
    Row(Modifier.fillMaxWidth().padding(vertical = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.width(44.dp).height(66.dp).clip(Tok.RSm).background(Tok.Surface2), contentAlignment = Alignment.Center) {
            val url = artUrl(base, c.poster_url, 360)
            if (url != null) Art(url, Modifier.fillMaxSize())
            else Icon(Icons.Image, size = 16.dp, tint = Tok.TextDim)
        }
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(c.title + (c.year?.let { " · $it" } ?: ""), Type.Label, maxLines = 2)
            c.original_title?.takeIf { it != c.title && it.isNotBlank() }?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 1) }
            c.overview?.takeIf { it.isNotBlank() }?.let { T(it, Type.Caption, Tok.TextSecondary, maxLines = 2) }
            Spacer(Modifier.height(Tok.Sp1))
            // How sure the server was: a short bar and its figure.
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.width(48.dp).height(3.dp).clip(Tok.RPill).background(Tok.Surface3)) {
                    Box(Modifier.fillMaxWidth(c.score.toFloat().coerceIn(0f, 1f)).height(3.dp).background(if (pct >= 80) Tok.Success else Tok.TextSecondary))
                }
                Spacer(Modifier.width(Tok.Sp2))
                T("$pct %", Type.Caption, Tok.TextMuted)
            }
        }
        Spacer(Modifier.width(Tok.Sp2))
        Button(stringResource(Res.string.identify_choose), onChoose, kind = ButtonKind.Contrast, enabled = busy == null, busy = busy == c.external_id)
    }
}

@Composable
private fun NothingLeft() {
    Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp10), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(Modifier.size(64.dp).clip(Tok.RPill).background(Tok.Surface2), contentAlignment = Alignment.Center) {
            Icon(Icons.Check, size = 26.dp, tint = Tok.Success)
        }
        Spacer(Modifier.height(Tok.Sp4))
        T(stringResource(Res.string.identify_nothing), Type.Heading)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.identify_nothing_text), Type.Body, Tok.TextMuted, modifier = Modifier.padding(horizontal = Tok.Sp6))
    }
}
