package dev.protoflix.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.MusicSearch
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Presence
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.player.clock
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.delay

private val LETTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789".map { it.toString() }

/** Searching with a remote: a keyboard that is always there, the results appearing beside it as letters come. */
@Composable
fun SearchScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    var query by remember { mutableStateOf(entry.keep("query") { "" }) }
    var results by remember { mutableStateOf(entry.keep<List<Item>>("results") { emptyList() }) }
    var failed by remember { mutableStateOf<Throwable?>(null) }
    var searched by remember { mutableStateOf(false) }
    var music by remember { mutableStateOf(entry.keep<MusicSearch?>("music") { null }) }
    val recent by rememberLoad("search:recent") { session.api!!.items(sort = "added_desc", limit = 20).items.filter { it.kind == "movie" || it.kind == "series" } }

    LaunchedEffect(query) {
        entry.memo["query"] = query
        if (query.length < 2) { results = emptyList(); music = null; searched = false; return@LaunchedEffect }
        delay(260)
        try {
            results = session.api!!.search(query).items.filter { it.kind == "movie" || it.kind == "series" || it.kind == "personal_video" }
            entry.memo["results"] = results
            // The music too, on a server that has some for this account; asked the same way as the rail asks.
            val api = session.api!!
            val hasMusic = runCatching { Presence.of("music") { api.albums(null, limit = 1).total > 0 } }.getOrDefault(false)
            music = if (hasMusic) runCatching { api.musicSearch(query) }.getOrNull()?.takeIf { !it.isEmpty } else null
            entry.memo["music"] = music
            failed = null
        } catch (e: Exception) {
            failed = e
        }
        searched = true
    }

    Row(Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, top = 56.dp)) {
        Column(Modifier.width(500.dp)) {
            Row(
                Modifier.fillMaxWidth500().height(72.dp).clip(Tok.RMd).background(Tok.Surface2).padding(horizontal = 22.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Icon(Icons.Search, 28.dp, Tok.TextMuted)
                if (query.isEmpty()) T(stringResource(R.string.search_hint), Type.Title, Tok.TextDim, maxLines = 1)
                else T(query, Type.Title, maxLines = 1)
            }
            Box(Modifier.height(28.dp))
            RemoteKeyboard(query) { query = it }
        }
        Box(Modifier.padding(start = 48.dp).fillMaxHeight()) {
            val error = failed
            val found = rememberLazyGridState()
            val recentGrid = rememberLazyGridState()
            when {
                error != null -> ErrorPage(error)
                results.isNotEmpty() || music != null -> LazyVerticalGrid(
                    GridCells.Fixed(5),
                    Modifier.fadeEdges(top = 40.dp, showTop = { found.canScrollBackward }),
                    state = found,
                    contentPadding = PaddingValues(end = 64.dp, top = Tok.RingRoom, bottom = 64.dp),
                    horizontalArrangement = Arrangement.spacedBy(24.dp),
                    verticalArrangement = Arrangement.spacedBy(24.dp),
                ) {
                    itemsIndexed(results, key = { _, it -> it.id }) { _, item ->
                        PosterCard(item, "item:${item.id}", onFocus = {}) { nav.push(Screen.Title(item.id)) }
                    }
                    music?.let { found -> musicResults(found, onOpen = { nav.push(it) }) }
                }
                searched -> EmptyState(Icons.Search, stringResource(R.string.search_none, query))
                // Before any letter, something to watch rather than an empty half of the screen.
                query.length < 2 -> (recent as? Load.Ready)?.value?.takeIf { it.isNotEmpty() }?.let { list ->
                    Column {
                        T(stringResource(R.string.sort_recent), Type.Title, modifier = Modifier.padding(top = 18.dp, bottom = 14.dp))
                        LazyVerticalGrid(
                            GridCells.Fixed(5),
                            Modifier.fadeEdges(top = 40.dp, showTop = { recentGrid.canScrollBackward }),
                            state = recentGrid,
                            contentPadding = PaddingValues(end = 64.dp, top = Tok.RingRoom, bottom = 64.dp),
                            horizontalArrangement = Arrangement.spacedBy(24.dp),
                            verticalArrangement = Arrangement.spacedBy(24.dp),
                        ) {
                            itemsIndexed(list, key = { _, it -> it.id }) { _, item ->
                                PosterCard(item, "item:${item.id}", onFocus = {}) { nav.push(Screen.Title(item.id)) }
                            }
                        }
                    }
                }
            }
        }
    }
}

private fun Modifier.fillMaxWidth500() = this.width(500.dp)

/** The keyboard that is always on screen, letters and digits as a remote reaches them: the search's, and a module's. */
@Composable
internal fun RemoteKeyboard(query: String, onChange: (String) -> Unit) {
    Column {
        for (row in LETTERS.chunked(6)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.liftFocus().padding(bottom = 8.dp)) {
                for (c in row) Key(c, "key:$c", default = c == "A") { onChange(query + c.lowercase()) }
            }
        }
        Row(Modifier.liftFocus(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            WideKey(stringResource(R.string.search_space), 186.dp, "key:space") { if (query.isNotEmpty()) onChange("$query ") }
            WideKey(stringResource(R.string.search_delete), 186.dp, "key:del") { onChange(query.dropLast(1)) }
            WideKey(stringResource(R.string.search_clear), 112.dp, "key:clear") { onChange("") }
        }
    }
}

/** The music found, under the films: artists, albums, then tracks, each tune playing its album from itself. */
private fun LazyGridScope.musicResults(found: MusicSearch, onOpen: (Screen) -> Unit) {
    if (found.artists.isNotEmpty()) {
        item(key = "m:artists:title", span = { GridItemSpan(maxLineSpan) }) { MusicHeading(R.string.music_artists_found) }
        item(key = "m:artists", span = { GridItemSpan(maxLineSpan) }) {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                items(found.artists, key = { it.id }) { a ->
                    Column(Modifier.width(180.dp).liftFocus(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Box(
                            Modifier
                                .tvPress("m:artist:${a.id}", radius = 90.dp) { onOpen(Screen.Artist(a.id, a.name)) }
                                .size(180.dp)
                                .clip(CircleShape)
                                .background(Tok.Surface2),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (a.cover_url != null) Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize())
                            else Icon(Icons.User, 56.dp, Tok.TextMuted)
                        }
                        T(a.name, Type.Label, maxLines = 1)
                    }
                }
            }
        }
    }
    if (found.albums.isNotEmpty()) {
        item(key = "m:albums:title", span = { GridItemSpan(maxLineSpan) }) { MusicHeading(R.string.music_albums) }
        itemsIndexed(found.albums, key = { _, a -> "m:album:${a.id}" }) { _, a -> AlbumCard(a, "m:album:${a.id}") { onOpen(Screen.Album(a.id)) } }
    }
    if (found.tracks.isNotEmpty()) {
        item(key = "m:tracks:title", span = { GridItemSpan(maxLineSpan) }) { MusicHeading(R.string.music_tracks_found) }
        found.tracks.take(12).forEach { t ->
            item(key = "m:track:${t.id}", span = { GridItemSpan(maxLineSpan) }) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .tvPress("m:track:${t.id}", radius = 12.dp, grow = 1.01f, enabled = t.available) { onOpen(Screen.MusicPlayer(t.album_id, 0, trackId = t.id)) }
                        .clip(Tok.RMd)
                        .background(Tok.Surface2)
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(18.dp),
                ) {
                    Box(Modifier.size(56.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(t.cover_url, t.album_id, ArtWidth.Large, Modifier.fillMaxSize()) }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        T(t.title, Type.Label, maxLines = 1)
                        T(listOfNotNull(t.artist, t.album_title).filter { it.isNotBlank() }.joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                    T(clock(t.duration_ms), Type.Numbers, Tok.TextMuted, maxLines = 1)
                }
            }
        }
    }
}

@Composable
private fun MusicHeading(label: Int) {
    T(stringResource(label), Type.Title, maxLines = 1, modifier = Modifier.padding(top = 24.dp))
}

@Composable
private fun Key(label: String, key: String, default: Boolean = false, onClick: () -> Unit) {
    Box(
        Modifier
            .tvPress(key, default, radius = 10.dp, grow = 1.08f, onClick = onClick)
            .size(76.dp)
            .clip(Tok.RSm)
            .background(Tok.Surface2),
        contentAlignment = Alignment.Center,
    ) { T(label, Type.Title) }
}

@Composable
private fun WideKey(label: String, width: androidx.compose.ui.unit.Dp, key: String, onClick: () -> Unit) {
    Box(
        Modifier
            .tvPress(key, radius = 10.dp, grow = 1.05f, onClick = onClick)
            .size(width, 68.dp)
            .clip(Tok.RSm)
            .background(Tok.Surface3),
        contentAlignment = Alignment.Center,
    ) { T(label, Type.Small, Tok.TextSecondary, maxLines = 1) }
}
