package dev.protoflix.mobile.screens

import dev.protoflix.mobile.screens.initials
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.LazyRow
import org.jetbrains.compose.resources.pluralStringResource
import dev.protoflix.mobile.res.credits_works
import dev.protoflix.mobile.res.search_genre_series
import dev.protoflix.mobile.res.search_genre_movies
import dev.protoflix.mobile.res.search_sagas
import dev.protoflix.mobile.res.search_people
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.core.api.SearchResults
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.MusicSearch
import dev.protoflix.mobile.music.MusicResults
import androidx.compose.foundation.lazy.grid.GridItemSpan
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.search_hint
import dev.protoflix.mobile.res.search_label
import dev.protoflix.mobile.res.search_none
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.Alignment
import androidx.compose.foundation.layout.fillMaxWidth
import dev.protoflix.mobile.res.search_clear
import dev.protoflix.mobile.res.search_recent
import dev.protoflix.mobile.res.search_new

/** Search as one types, from two letters, once typing pauses. */
@Composable
fun SearchScreen() {
    val api = LocalSession.current.api ?: return
    var query by rememberSaveable { mutableStateOf("") }
    var settled by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { if (query.isEmpty()) runCatching { focus.requestFocus() } }
    LaunchedEffect(query) {
        delay(300)
        settled = query.trim()
    }

    val settings = LocalPlatform.current.settings
    // The last searches, kept on this device only: a touch asks again.
    var recent by remember { mutableStateOf(settings[RECENT].orEmpty().split('\n').filter { it.isNotBlank() }) }
    Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars)) {
        T(stringResource(Res.string.search_label), Type.Hero, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp6, bottom = Tok.Sp3))
        Field(
            "", query, { query = it },
            Modifier.padding(horizontal = Tok.Gutter).focusRequester(focus),
            placeholder = stringResource(Res.string.search_hint), ime = ImeAction.Search,
            leading = Icons.Search, onClear = { query = "" }, clearLabel = stringResource(Res.string.search_clear),
        )
        Spacer(Modifier.height(Tok.Sp4))
        if (settled.length < 2) {
            if (recent.isNotEmpty()) {
                T(stringResource(Res.string.search_recent), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, top = Tok.Sp2, bottom = Tok.Sp3))
                FlowRow(
                    Modifier.padding(horizontal = Tok.Gutter),
                    horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
                ) {
                    recent.forEach { r ->
                        Row(
                            Modifier.heightIn(min = 40.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.1f))
                                .clickable(role = Role.Button, onClickLabel = r) { query = r }.padding(horizontal = Tok.Sp4),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(Icons.History, size = 16.dp, tint = Tok.TextMuted)
                            Spacer(Modifier.width(Tok.Sp2))
                            T(r, Type.Label, maxLines = 1)
                        }
                    }
                }
            }
            // Something to pick before typing anything: what came in last.
            val news = rememberLoad("search:news") { api.items(sort = "added_desc", limit = 12).items }
            (news.state as? Load.Ready)?.value?.takeIf { it.isNotEmpty() }?.let { items ->
                T(stringResource(Res.string.search_new), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, top = Tok.Sp6, bottom = Tok.Sp3))
                val gone = deletedTitles()
                LazyVerticalGrid(
                    GridCells.Adaptive(104.dp),
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp8),
                    horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
                    verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
                ) { items(items.without(gone), key = { it.id }) { PosterCard(it, subtitle = it.year?.toString()) } }
            }
        }
        if (settled.length >= 2) {
            val music = LocalSession.current.hasMusic
            val load = rememberLoad("search:$settled:$music") {
                coroutineScope {
                    val sounds = async { if (music) runCatching { api.musicSearch(settled) }.getOrNull() else null }
                    api.search(settled, limit = 60) to sounds.await()
                }
            }
            when (val state = load.state) {
                Load.Loading -> CenteredSpinner()
                is Load.Failed -> Failure(state.error, load.retry)
                is Load.Ready -> {
                    // A search that found something is kept among the recent ones, newest first, eight at most.
                    LaunchedEffect(settled) {
                        val (items, sounds) = state.value
                        if (items.items.isNotEmpty() || items.people.isNotEmpty() || items.sagas.isNotEmpty() || items.genres.isNotEmpty() || (sounds != null && !sounds.isEmpty)) {
                            recent = (listOf(settled) + recent.filterNot { it.equals(settled, ignoreCase = true) }).take(8)
                            settings[RECENT] = recent.joinToString("\n")
                        }
                    }
                    Results(state.value.first, state.value.second, settled, rememberRequestsOn())
                }
            }
        }
    }
}

@Composable
private fun Results(found: SearchResults, music: MusicSearch?, query: String, requests: Boolean) {
    val items = found.items
    val catalog = found.people.isNotEmpty() || found.sagas.isNotEmpty() || found.genres.isNotEmpty()
    if (items.isEmpty() && !catalog && (music == null || music.isEmpty)) {
        T(stringResource(Res.string.search_none), Type.Body, Tok.TextMuted, Modifier.padding(horizontal = Tok.Gutter))
        if (requests) AskLink(query, Modifier.padding(horizontal = Tok.Gutter))
        return
    }
    val gone = deletedTitles()
    LazyVerticalGrid(
        GridCells.Adaptive(104.dp),
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp8),
        horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
        verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
    ) {
        if (catalog) item(key = "catalog", span = { GridItemSpan(maxLineSpan) }) { CatalogFinds(found) }
        if (music != null && !music.isEmpty) item(key = "music", span = { GridItemSpan(maxLineSpan) }) { MusicResults(music) }
        // Keyed: a title deleted from the results leaves without the grid losing its place (audit V1, zone 13).
        items(items.without(gone).distinctBy { it.id }, key = { it.id }) { PosterCard(it, subtitle = it.year?.toString()) }
        if (requests) item(key = "ask", span = { GridItemSpan(maxLineSpan) }) { AskLink(query) }
    }
}

/**
 * Above the titles: the genres found (a chip for its films, one for its series, as on the web), the people by name,
 * the sagas. Each row only when something was found.
 */
@Composable
private fun CatalogFinds(found: SearchResults) {
    val nav = LocalNav.current
    val base = LocalSession.current.server.orEmpty()
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
        if (found.genres.isNotEmpty()) {
            val movies = stringResource(Res.string.search_genre_movies)
            val series = stringResource(Res.string.search_genre_series)
            LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                for (g in found.genres) {
                    if (g.movies > 0) item(key = "m:${g.name}") { Chip("${g.name} ($movies)") { nav.open(Route.Genre("movie", g.name)) } }
                    if (g.series > 0) item(key = "s:${g.name}") { Chip("${g.name} ($series)") { nav.open(Route.Genre("series", g.name)) } }
                }
            }
        }
        if (found.people.isNotEmpty()) {
            T(stringResource(Res.string.search_people), Type.Section)
            LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                items(found.people, key = { it.id }) { p ->
                    Column(Modifier.width(84.dp).press(p.name) { nav.open(Route.Person(p.id, p.name)) }, horizontalAlignment = Alignment.CenterHorizontally) {
                        Box(Modifier.size(72.dp).clip(Tok.RPill).background(Tok.Surface2), contentAlignment = Alignment.Center) {
                            if (p.photo_url == null) T(initials(p.name), Type.Label, Tok.TextMuted)
                            else Art(artUrl(base, p.photo_url, ArtWidth.Small), Modifier.fillMaxSize())
                        }
                        Spacer(Modifier.height(Tok.Sp2))
                        T(p.name, Type.Caption, Tok.TextSecondary, maxLines = 2)
                    }
                }
            }
        }
        if (found.sagas.isNotEmpty()) {
            T(stringResource(Res.string.search_sagas), Type.Section)
            LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                items(found.sagas, key = { it.id }) { c ->
                    Column(Modifier.width(104.dp).press(c.name) { nav.open(Route.Saga(c.id, c.name)) }) {
                        Box(Modifier.fillMaxWidth().aspectRatio(2f / 3f).clip(Tok.RCard).background(Tok.Surface2)) {
                            Art(artUrl(base, c.poster_url, ArtWidth.Small), Modifier.fillMaxSize(), key = c.id)
                        }
                        Spacer(Modifier.height(Tok.Sp2))
                        T(c.name, Type.Caption, Tok.TextSecondary, maxLines = 2)
                        if (c.item_count > 0) T(pluralStringResource(Res.plurals.credits_works, c.item_count, c.item_count), Type.Caption, Tok.TextDim, maxLines = 1)
                    }
                }
            }
        }
        if (found.genres.isNotEmpty() || found.people.isNotEmpty() || found.sagas.isNotEmpty()) Spacer(Modifier.height(Tok.Sp2))
    }
}

@Composable
private fun Chip(label: String, onClick: () -> Unit) {
    T(
        label, Type.Label, Tok.TextSecondary,
        Modifier.heightIn(min = 40.dp).clip(Tok.RPill).background(Tok.Surface2).clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
        maxLines = 1,
    )
}

/** Where the last searches are kept, on this device. */
private const val RECENT = "recent_searches"
