package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.credits_person_none
import dev.protoflix.mobile.res.credits_saga
import dev.protoflix.mobile.res.credits_works
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.rise
import androidx.compose.ui.layout.layout
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/*
 * Who made a title and the saga it belongs to, as on the web (/personne, /saga) and the TV: the works among what this
 * account can see, the latest first for a person, in order for a saga.
 */

/** How many works a page lists: a person's or a saga's fit, without paging. */
private const val WORKS = 120

/** Someone credited (a face of the cast): their photo, their name, what they are credited on here. */
@Composable
fun PersonScreen(id: String, name: String) {
    val api = LocalSession.current.api ?: return
    val base = LocalSession.current.server.orEmpty()
    val person = rememberLoad("person:$id") { api.person(id) }
    val works = rememberLoad("person:$id:works") { api.items(person = id, sort = "year_desc", limit = WORKS) }
    val p = (person.state as? Load.Ready)?.value
    Works(works) {
        Column(Modifier.fillMaxWidth().padding(top = Tok.Sp6, bottom = Tok.Sp5), horizontalAlignment = Alignment.CenterHorizontally) {
            Box(Modifier.size(132.dp).shadow(18.dp, Tok.RPill).clip(Tok.RPill).background(Tok.Surface2), contentAlignment = Alignment.Center) {
                val photo = artUrl(base, p?.photo_url, ArtWidth.Small)
                if (photo != null) Art(photo, Modifier.fillMaxSize(), key = id)
                else T(initials(p?.name ?: name), Type.Title, Tok.TextSecondary)
            }
            Spacer(Modifier.height(Tok.Sp4))
            T(p?.name ?: name, Type.Hero, align = TextAlign.Center, maxLines = 2)
            Count(works)
        }
    }
}

/** A saga: its backdrop, its name, its titles. */
@Composable
fun SagaScreen(id: String, name: String) {
    val api = LocalSession.current.api ?: return
    val base = LocalSession.current.server.orEmpty()
    val saga = rememberLoad("saga:$id") { api.collection(id) }
    // In order, the first one first: the server sorts by the latest year only.
    val works = rememberLoad("saga:$id:works") { api.items(collection = id, sort = "year_desc", limit = WORKS).let { it.copy(items = it.items.reversed()) } }
    val s = (saga.state as? Load.Ready)?.value
    Works(works, inset = false) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 10f)) {
            Art(artUrl(base, s?.backdrop_url, ArtWidth.Medium), Modifier.fillMaxSize(), key = id)
            Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.25f), 0.45f to Color.Transparent, 1f to Tok.Bg)))
            Column(Modifier.align(Alignment.BottomStart).padding(horizontal = Tok.Gutter, vertical = Tok.Sp4)) {
                T(stringResource(Res.string.credits_saga).uppercase(), Type.Caption, Tok.TextSecondary)
                T(s?.name ?: name, Type.Hero, maxLines = 3)
                Count(works)
            }
        }
    }
}

@Composable
private fun Count(works: dev.protoflix.mobile.ui.Loaded<dev.protoflix.core.api.Page<Item>>) {
    val page = (works.state as? Load.Ready)?.value ?: return
    val n = page.total ?: page.items.size
    if (n > 0) T(pluralStringResource(Res.plurals.credits_works, n, n), Type.Body, Tok.TextMuted)
}

/** The page: [head] above a grid of posters, and a way back over it. */
@Composable
private fun Works(works: dev.protoflix.mobile.ui.Loaded<dev.protoflix.core.api.Page<Item>>, inset: Boolean = true, head: @Composable () -> Unit) {
    val nav = LocalNav.current
    Box(Modifier.fillMaxSize()) {
        LazyVerticalGrid(
            GridCells.Adaptive(104.dp),
            Modifier.fillMaxSize().then(if (inset) Modifier.windowInsetsPadding(WindowInsets.statusBars) else Modifier),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp10),
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
        ) {
            // The head spans the width, past the gutters when it is a picture.
            item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
                Box(if (inset) Modifier else Modifier.pastGutters()) { head() }
            }
            when (val s = works.state) {
                Load.Loading -> item(key = "wait", span = { GridItemSpan(maxLineSpan) }) { Box(Modifier.fillMaxWidth().height(160.dp)) { CenteredSpinner() } }
                is Load.Failed -> item(key = "failed", span = { GridItemSpan(maxLineSpan) }) { Failure(s.error, works.retry) }
                is Load.Ready -> if (s.value.items.isEmpty()) {
                    item(key = "none", span = { GridItemSpan(maxLineSpan) }) {
                        T(stringResource(Res.string.credits_person_none), Type.Body, Tok.TextMuted, align = TextAlign.Center, modifier = Modifier.fillMaxWidth().padding(Tok.Sp6))
                    }
                } else itemsIndexed(s.value.items, key = { _, it -> it.id }) { i, it -> PosterCard(it, Modifier.rise(i % 12), subtitle = it.year?.toString()) }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
    }
}

/** Wider than the grid by its gutters, on both sides: a picture from edge to edge. */
private fun Modifier.pastGutters(): Modifier = layout { m, c ->
    val extra = Tok.Gutter.roundToPx() * 2
    val w = c.maxWidth + extra
    val p = m.measure(c.copy(minWidth = w, maxWidth = w))
    layout(c.maxWidth, p.height) { p.place(-extra / 2, 0) }
}

/** « Denis Villeneuve » → « DV »: drawn when someone has no photo, as on the web. */
internal fun initials(name: String): String =
    name.split(' ', '-').filter { it.isNotBlank() }.let { if (it.size > 1) listOf(it.first(), it.last()) else it }
        .mapNotNull { it.firstOrNull()?.uppercaseChar() }.joinToString("")
