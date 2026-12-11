package dev.protoflix.tv.ui.screens



import android.view.KeyEvent as NativeKey
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Photo
import dev.protoflix.tv.R
import dev.protoflix.tv.data.PhotoAlbum
import dev.protoflix.tv.data.moment
import dev.protoflix.tv.data.monthsOf
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.bleed
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.delay
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

private const val SLIDE_MS = 6000L

/**
 * Ma bibliothèque: what the account sent to its own space, seen by it alone. Its videos in a row, then its photos by
 * month, newest first; a photo opens full screen, and the remote walks the whole album from there.
 */
@Composable
fun MyLibraryScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val api = session.api!!
    val album = remember(session.account?.id) { PhotoAlbum.of(session.account?.id) }
    val grid = remember { entry.keep("grid") { LazyGridState() } }
    val space by rememberLoad("mylibrary", TITLES_REFRESH_MS) { api.myLibrary() }
    val libraryId = (space as? Load.Ready)?.value?.library_id
    val videos by rememberLoad("mylibrary:videos:$libraryId", TITLES_REFRESH_MS) {
        if (libraryId == null) emptyList() else api.items(library = libraryId, sort = "added_desc", limit = 60).items
    }
    LaunchedEffect(Unit) { runCatching { if (album.photos.isEmpty()) album.more(api) else album.refresh(api) } }
    // Pages by the row, ahead of the remote.
    LaunchedEffect(grid) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (last >= grid.layoutInfo.totalItemsCount - 24) runCatching { album.more(api) }
        }
    }
    val films = (videos as? Load.Ready)?.value.orEmpty()
    val photos = album.photos
    val months = remember(photos.size, photos.firstOrNull()?.id) { monthsOf(photos.toList()) }
    val locale = LocalConfiguration.current.locales[0]

    if (album.total == 0 && films.isEmpty() && space is Load.Ready) {
        EmptyState(Icons.FolderLock, stringResource(R.string.mylib_empty_title), stringResource(R.string.mylib_empty_text), Modifier.padding(start = Tok.PageStart))
        return
    }
    LazyVerticalGrid(
        GridCells.Fixed(6),
        Modifier.fillMaxSize().background(Tok.Bg).fadeEdges(top = 40.dp, showTop = { grid.canScrollBackward }),
        state = grid,
        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
            Column(Modifier.padding(bottom = 20.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                T(stringResource(R.string.nav_my_library), Type.H1, maxLines = 1)
                T(stringResource(R.string.mylib_private), Type.Small, Tok.TextMuted, maxLines = 1)
            }
        }
        if (films.isNotEmpty()) {
            item(key = "videos-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.mylib_videos), Type.Title, maxLines = 1) }
            item(key = "videos", span = { GridItemSpan(maxLineSpan) }) {
                LazyRow(Modifier.bleed(start = Tok.RingRoom, end = 64.dp), contentPadding = PaddingValues(start = Tok.RingRoom, top = 4.dp, bottom = 28.dp, end = 64.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                    items(films, key = { it.id }) { v ->
                        StillCard(v.backdrop?.url, v.id, v.title, v.duration_ms?.let { formatDuration(LocalContext.current, it) }, key = "video:${v.id}", width = 400.dp) {
                            nav.push(Screen.Title(v.id))
                        }
                    }
                }
            }
        }
        for ((month, range) in months) {
            item(key = "month:${month ?: "none"}:${range.first}", span = { GridItemSpan(maxLineSpan) }) {
                T(monthName(month, locale) ?: stringResource(R.string.mylib_undated), Type.Title, maxLines = 1, modifier = Modifier.padding(top = 18.dp, bottom = 4.dp))
            }
            for (i in range) {
                val p = photos[i]
                item(key = "photo:${p.id}", contentType = "photo") {
                    Box(
                        Modifier
                            .tvPress("photo:${p.id}", default = i == 0 && films.isEmpty(), radius = 10.dp, grow = 1.06f) { nav.push(Screen.Photo(i)) }
                            .fillMaxWidth()
                            .aspectRatio(1f)
                            .clip(Tok.RSm)
                            .background(Tok.Surface2),
                    ) {
                        Artwork(p.thumbnail(320), p.id, ArtWidth.Large, Modifier.fillMaxSize())
                    }
                }
            }
        }
    }
}

private fun monthName(m: java.time.YearMonth?, locale: Locale): String? =
    m?.format(DateTimeFormatter.ofPattern("LLLL yyyy", locale))?.replaceFirstChar { it.titlecase(locale) }

/**
 * One photo, full screen. Left and right walk the album, OK shows or hides what it is, Play starts a slideshow that
 * keeps the screen awake. With "Fondus" off, photos change at once.
 */
@Composable
fun PhotoViewerScreen(args: Screen.Photo) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val fx = LocalEffects.current
    val view = LocalView.current
    val api = session.api!!
    val album = remember(session.account?.id) { PhotoAlbum.of(session.account?.id) }
    var index by remember { mutableIntStateOf(args.index) }
    var info by remember { mutableStateOf(true) }
    var playing by remember { mutableStateOf(false) }
    val photos = album.photos
    val photo = photos.getOrNull(index)
    LaunchedEffect(index) { if (index >= photos.size - 8) runCatching { album.more(api) } }
    LaunchedEffect(playing, index) {
        if (!playing) return@LaunchedEffect
        delay(SLIDE_MS)
        if (index < photos.lastIndex) index++ else playing = false
    }
    LaunchedEffect(playing) { if (playing) info = false }
    DisposableEffect(playing) {
        view.keepScreenOn = playing
        onDispose { view.keepScreenOn = false }
    }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .focusRequester(focus)
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when (e.nativeKeyEvent.keyCode) {
                    NativeKey.KEYCODE_DPAD_LEFT -> { if (index > 0) index--; true }
                    NativeKey.KEYCODE_DPAD_RIGHT -> { if (index < photos.lastIndex) index++; true }
                    NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_DPAD_UP, NativeKey.KEYCODE_DPAD_DOWN -> { info = !info; true }
                    NativeKey.KEYCODE_MEDIA_PLAY_PAUSE, NativeKey.KEYCODE_MEDIA_PLAY, NativeKey.KEYCODE_MEDIA_PAUSE -> { playing = !playing; true }
                    else -> false
                }
            }
            .focusable(),
        contentAlignment = Alignment.Center,
    ) {
        if (photo == null) {
            LaunchedEffect(Unit) { nav.back() }
            return@Box
        }
        key(photo.id) {
            val shown = remember { Animatable(if (fx.dissolves) 0f else 1f) }
            LaunchedEffect(Unit) { shown.animateTo(1f, tween(if (fx.dissolves) 450 else 0)) }
            Box(Modifier.fillMaxSize().graphicsLayer { alpha = shown.value }) {
                Artwork(photo.thumbnail(1280), photo.id, ArtWidth.Large, Modifier.fillMaxSize(), scale = ContentScale.Fit, drawnBehind = false)
            }
        }
        // The next one is asked for already: the remote never waits on it.
        photos.getOrNull(index + 1)?.let { n -> Box(Modifier.fillMaxSize().graphicsLayer { alpha = 0f }) { Artwork(n.thumbnail(1280), n.id, ArtWidth.Large, Modifier.fillMaxSize(), scale = ContentScale.Fit, drawnBehind = false) } }
        if (info) PhotoInfo(photo, index, album.total ?: photos.size, playing, Modifier.align(Alignment.BottomStart))
    }
}

@Composable
private fun PhotoInfo(p: Photo, index: Int, total: Int, playing: Boolean, modifier: Modifier) {
    val locale = LocalConfiguration.current.locales[0]
    val date = p.moment?.format(DateTimeFormatter.ofLocalizedDateTime(FormatStyle.LONG, FormatStyle.SHORT).withLocale(locale))
    Column(
        modifier
            .fillMaxWidth()
            .background(Brush.verticalGradient(0f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.8f)))
            .padding(start = Tok.SafeX, end = Tok.SafeX, top = 80.dp, bottom = 48.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        T(date ?: p.name, Type.Title, maxLines = 1)
        T(listOfNotNull(p.camera?.takeIf { it.isNotBlank() }, "${index + 1} / $total").joinToString(" · "), Type.Small, Tok.TextSecondary, maxLines = 1)
        T(stringResource(if (playing) R.string.photo_hint_playing else R.string.photo_hint), Type.Small, Tok.TextMuted, maxLines = 1)
    }
}
