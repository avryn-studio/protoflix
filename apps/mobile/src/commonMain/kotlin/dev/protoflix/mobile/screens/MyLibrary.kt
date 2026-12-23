package dev.protoflix.mobile.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Photo
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.months
import dev.protoflix.mobile.res.mylib_count
import dev.protoflix.mobile.res.mylib_empty_text
import dev.protoflix.mobile.res.mylib_empty_title
import dev.protoflix.mobile.res.mylib_photos
import dev.protoflix.mobile.res.mylib_private
import dev.protoflix.mobile.res.mylib_title
import dev.protoflix.mobile.res.mylib_undated
import dev.protoflix.mobile.res.mylib_videos
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.rise
import org.jetbrains.compose.resources.stringArrayResource
import org.jetbrains.compose.resources.stringResource

/*
 * Ma bibliothèque, as on the TV (apps/tv/.../screens/MyLibrary.kt): what the account sent to its own space, seen by it
 * alone. Its videos in a row, then its photos by month, newest first; a photo opens full screen, a swipe walks the
 * album from there.
 */

/** The account's photos, read a page at a time and kept while the app runs: the grid and the viewer share them. */
object PhotoAlbum {
    private var account: String? = null
    val photos = mutableStateListOf<Photo>()
    var total by mutableStateOf<Int?>(null)
        private set
    private var cursor: String? = null
    private var done = false
    private var busy = false

    fun of(accountId: String?): PhotoAlbum {
        if (accountId != account) {
            account = accountId
            photos.clear()
            total = null
            cursor = null
            done = false
        }
        return this
    }

    /** The next page, if there is one and none is on its way. */
    suspend fun more(api: Api) {
        if (done || busy) return
        busy = true
        try {
            val page = api.photos(cursor)
            photos.addAll(page.items.filter { p -> photos.none { it.id == p.id } })
            total = page.total
            cursor = page.next_cursor
            done = page.next_cursor == null
        } finally {
            busy = false
        }
    }

    /** From the first page again: what was sent since shows first. */
    suspend fun refresh(api: Api) {
        val page = api.photos(null)
        val known = photos.map { it.id }.toSet()
        val fresh = page.items.filter { it.id !in known }
        if (fresh.isNotEmpty()) photos.addAll(0, fresh)
        total = page.total
    }
}

/** Year and month of a photo, from its camera's clock, else from when it was sent; null when neither reads. */
private fun monthOf(p: Photo): Pair<Int, Int>? {
    val text = p.taken_at ?: p.created_at
    val m = Regex("""^(\d{4})-(\d{2})""").find(text) ?: return null
    return m.groupValues[1].toInt() to m.groupValues[2].toInt()
}

@Composable
fun MyLibraryScreen() {
    dev.protoflix.mobile.ui.SecureScreen()
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val album = remember(session.account?.id) { PhotoAlbum.of(session.account?.id) }
    val space = rememberLoad("mylibrary") { api.myLibrary() }
    val info = (space.state as? Load.Ready)?.value
    val libraryId = info?.library_id
    // What the backup sends while the page is open shows in the album.
    val sent = dev.protoflix.mobile.LocalPlatform.current.photos?.status?.collectAsState()?.value?.saved
    LaunchedEffect(sent) { if (sent != null && album.total != null) runCatching { album.refresh(api) } }
    val videos = rememberLoad("mylibrary:videos:$libraryId") {
        if (libraryId == null) emptyList() else api.items(library = libraryId, sort = "added_desc", limit = 60).items
    }
    LaunchedEffect(Unit) { runCatching { if (album.photos.isEmpty()) album.more(api) else album.refresh(api) } }
    val grid = rememberLazyGridState()
    LaunchedEffect(grid) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (last >= grid.layoutInfo.totalItemsCount - 30) runCatching { album.more(api) }
        }
    }
    val films = (videos.state as? Load.Ready)?.value.orEmpty()
    val photos = album.photos
    val months = stringArrayResource(Res.array.months)
    // Runs of the same month, in the album's order (newest first).
    val groups = remember(photos.size, photos.firstOrNull()?.id) {
        val out = mutableListOf<Pair<Pair<Int, Int>?, IntRange>>()
        var start = 0
        for (i in 1..photos.size) {
            if (i == photos.size || monthOf(photos[i]) != monthOf(photos[start])) {
                if (photos.isNotEmpty()) out += monthOf(photos[start]) to (start until i)
                start = i
            }
        }
        out
    }
    val nothing = album.total == 0 && films.isEmpty() && space.state is Load.Ready
    val base = session.server.orEmpty()

    LazyVerticalGrid(
        GridCells.Adaptive(108.dp),
        Modifier.fillMaxSize().drawBehind {
            drawRect(Brush.verticalGradient(0f to Tok.HueSeries.copy(alpha = 0.55f), 1f to Tok.Bg, startY = 0f, endY = 320.dp.toPx()))
        },
        state = grid,
        contentPadding = PaddingValues(bottom = Tok.Sp10),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
            Column(Modifier.windowInsetsPadding(WindowInsets.statusBars)) {
                Row(Modifier.padding(start = Tok.Sp1, top = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                    IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                }
                T(stringResource(Res.string.mylib_title), Type.Hero, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp2))
                Row(Modifier.padding(start = Tok.Gutter + 2.dp, top = Tok.Sp1, bottom = Tok.Sp4), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.User, size = 14.dp, tint = Tok.TextMuted)
                    Spacer(Modifier.width(6.dp))
                    val used = info?.used_bytes?.takeIf { it > 0 }?.let { bytes(it) }
                    T(listOfNotNull(stringResource(Res.string.mylib_private), used).joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
                }
                PhotoBackupRow { nav.open(Route.PhotoBackup) }
            }
        }
        if (nothing) {
            item(key = "empty", span = { GridItemSpan(maxLineSpan) }) {
                Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter, vertical = Tok.Sp10), horizontalAlignment = Alignment.CenterHorizontally) {
                    Icon(Icons.Folder, size = 40.dp, tint = Tok.TextDim)
                    Spacer(Modifier.height(Tok.Sp3))
                    T(stringResource(Res.string.mylib_empty_title), Type.Heading)
                    Spacer(Modifier.height(Tok.Sp2))
                    T(stringResource(Res.string.mylib_empty_text), Type.Body, Tok.TextMuted, align = androidx.compose.ui.text.style.TextAlign.Center)
                }
            }
        }
        if (films.isNotEmpty()) {
            item(key = "videos", span = { GridItemSpan(maxLineSpan) }) {
                Column(Modifier.padding(bottom = Tok.Sp6)) {
                    T(stringResource(Res.string.mylib_videos), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, bottom = Tok.Sp3))
                    LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                        itemsIndexed(films, key = { _, v -> v.id }) { i, v ->
                            Box(Modifier.rise(i)) {
                                WideCard(v, v.title, v.duration_ms?.let { duration(it) }, null, 240.dp) { nav.open(Route.Title(v.id)) }
                            }
                        }
                    }
                }
            }
        }
        if (photos.isNotEmpty()) {
            item(key = "photos-title", span = { GridItemSpan(maxLineSpan) }) {
                T(stringResource(Res.string.mylib_photos), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp))
            }
        }
        for ((month, range) in groups) {
            item(key = "month:${month}:${range.first}", span = { GridItemSpan(maxLineSpan) }) {
                val name = month?.let { (y, m) -> "${months.getOrNull(m - 1).orEmpty().replaceFirstChar { it.uppercase() }} $y" } ?: stringResource(Res.string.mylib_undated)
                T(name, Type.Label.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), Tok.TextSecondary, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, top = Tok.Sp4, bottom = Tok.Sp2))
            }
            for (i in range) {
                val p = photos[i]
                item(key = "photo:${p.id}", contentType = "photo") {
                    Box(Modifier.aspectRatio(1f).background(Tok.Surface2).press(p.name) { nav.open(Route.Photo(i)) }) {
                        AsyncImage(artUrl(base, p.thumbnail(320), 0), p.name, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                    }
                }
            }
        }
    }
}

/** One photo, full screen; a swipe walks the album, a touch shows or hides what it is, a double touch zooms in. */
@Composable
fun PhotoViewerScreen(route: Route.Photo) {
    dev.protoflix.mobile.ui.SecureScreen()
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val album = remember(session.account?.id) { PhotoAlbum.of(session.account?.id) }
    val photos = album.photos
    if (photos.isEmpty()) {
        LaunchedEffect(Unit) { nav.back() }
        return
    }
    SystemBack(enabled = true) { nav.back() }
    val pager = rememberPagerState(initialPage = route.index.coerceIn(0, photos.lastIndex)) { photos.size }
    LaunchedEffect(pager.currentPage) { if (pager.currentPage >= photos.size - 8) runCatching { album.more(api) } }
    var info by remember { mutableStateOf(true) }
    var zoomed by remember { mutableStateOf(false) }
    val base = session.server.orEmpty()

    Box(Modifier.fillMaxSize().background(Color.Black)) {
        HorizontalPager(pager, Modifier.fillMaxSize(), userScrollEnabled = !zoomed, beyondViewportPageCount = 1, key = { photos.getOrNull(it)?.id ?: it }) { page ->
            val p = photos.getOrNull(page) ?: return@HorizontalPager
            var scale by remember { mutableStateOf(1f) }
            var pan by remember { mutableStateOf(Offset.Zero) }
            val shown by animateFloatAsState(scale, tween(Motion.Normal, easing = Motion.Cine), label = "zoom")
            LaunchedEffect(pager.currentPage) { if (pager.currentPage != page) { scale = 1f; pan = Offset.Zero } }
            Box(
                Modifier.fillMaxSize()
                    .pointerInput(page) {
                        detectTapGestures(
                            onTap = { info = !info },
                            onDoubleTap = { at ->
                                if (scale > 1f) { scale = 1f; pan = Offset.Zero } else {
                                    scale = 2.5f
                                    pan = Offset((size.width / 2f - at.x) * 1.5f, (size.height / 2f - at.y) * 1.5f)
                                }
                                zoomed = scale > 1f
                            },
                        )
                    }
                    .then(
                        if (scale > 1f) Modifier.pointerInput(page, scale) {
                            detectDragGestures { change, drag -> change.consume(); pan += drag }
                        } else Modifier,
                    ),
            ) {
                AsyncImage(
                    artUrl(base, p.thumbnail(1280), 0), p.name,
                    Modifier.fillMaxSize().graphicsLayer { scaleX = shown; scaleY = shown; translationX = pan.x; translationY = pan.y },
                    contentScale = ContentScale.Fit,
                )
            }
        }
        val current = photos.getOrNull(pager.currentPage)
        AnimatedVisibility(info && current != null, Modifier.fillMaxSize(), enter = fadeIn(tween(Motion.Fast)), exit = fadeOut(tween(Motion.Fast))) {
            Box(Modifier.fillMaxSize()) {
                Box(
                    Modifier.fillMaxWidth().background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.6f), 1f to Color.Transparent))
                        .windowInsetsPadding(WindowInsets.safeDrawing).padding(Tok.Sp2),
                ) { IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() }) }
                current?.let { p ->
                    Column(
                        Modifier.align(Alignment.BottomStart).fillMaxWidth()
                            .background(Brush.verticalGradient(0f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.8f)))
                            .windowInsetsPadding(WindowInsets.safeDrawing)
                            .padding(start = Tok.Gutter, end = Tok.Gutter, top = Tok.Sp10, bottom = Tok.Sp5),
                    ) {
                        T(photoDate(p) ?: p.name, Type.Title.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold), maxLines = 1)
                        val count = stringResource(Res.string.mylib_count, pager.currentPage + 1, album.total ?: photos.size)
                        T(listOfNotNull(p.camera?.takeIf { it.isNotBlank() }, count).joinToString(" · "), Type.Small, Tok.TextSecondary, maxLines = 1)
                    }
                }
            }
        }
    }
}

/** "12 mars 2026 · 18:42", from the camera's clock (written without a zone: read as it is). */
@Composable
private fun photoDate(p: Photo): String? {
    val m = Regex("""^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2}))?""").find(p.taken_at ?: return null) ?: return null
    val (y, mo, d, h, mi) = m.destructured
    val months = stringArrayResource(Res.array.months)
    val day = "${d.toInt()} ${months.getOrNull(mo.toInt() - 1).orEmpty()} $y"
    return if (h.isNotEmpty()) "$day · $h:$mi" else day
}
