package dev.protoflix.mobile.screens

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
                    api.search(settled, limit = 60).items to sounds.await()
                }
            }
            when (val state = load.state) {
                Load.Loading -> CenteredSpinner()
                is Load.Failed -> Failure(state.error, load.retry)
                is Load.Ready -> {
                    // A search that found something is kept among the recent ones, newest first, eight at most.
                    LaunchedEffect(settled) {
                        val (items, sounds) = state.value
                        if (items.isNotEmpty() || (sounds != null && !sounds.isEmpty)) {
                            recent = (listOf(settled) + recent.filterNot { it.equals(settled, ignoreCase = true) }).take(8)
                            settings[RECENT] = recent.joinToString("\n")
                        }
                    }
                    Results(state.value.first, state.value.second)
                }
            }
        }
    }
}

@Composable
private fun Results(items: List<Item>, music: MusicSearch?) {
    if (items.isEmpty() && (music == null || music.isEmpty)) {
        T(stringResource(Res.string.search_none), Type.Body, Tok.TextMuted, Modifier.padding(horizontal = Tok.Gutter))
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
        if (music != null && !music.isEmpty) item(key = "music", span = { GridItemSpan(maxLineSpan) }) { MusicResults(music) }
        // Keyed: a title deleted from the results leaves without the grid losing its place (audit V1, zone 13).
        items(items.without(gone).distinctBy { it.id }, key = { it.id }) { PosterCard(it, subtitle = it.year?.toString()) }
    }
}

/** Where the last searches are kept, on this device. */
private const val RECENT = "recent_searches"
