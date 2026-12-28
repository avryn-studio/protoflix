package dev.protoflix.mobile.screens

import dev.protoflix.mobile.ui.rememberArrival
import dev.protoflix.mobile.ui.ArrivalOverlay
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.rise
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.links_offline
import dev.protoflix.mobile.res.title_delete
import org.jetbrains.compose.resources.stringResource

/** Each kind of content has its colour (DESIGN.md): the ground drawn when there is no image. */
fun hueOf(kind: String): Color = when (kind) {
    "movie" -> Tok.HueMovies
    "series", "season", "episode" -> Tok.HueSeries
    else -> Tok.Surface3
}

/** A poster and its title; touching it opens the title. */
@Composable
fun PosterCard(item: Item, modifier: Modifier = Modifier, subtitle: String? = null, progress: Float? = null) {
    val nav = LocalNav.current
    val session = LocalSession.current
    val base = session.server.orEmpty()
    // A film deleted here leaves at once, before the lists are read again.
    val deletion = LocalTitleDeletion.current
    if (deletion != null && item.id in deletion.gone) return
    // A long press offers to delete a film of this server (not one a link shares), to an administrator whose password is confirmed: the server checks it anyway.
    val account = session.account
    val longPress = if (deletion != null && item.kind == "movie" && item.origin == null && account?.isAdmin == true && !account.admin_password_required) {
        { deletion.ask(item) }
    } else null
    Column(modifier.press(item.title, onLongClick = longPress, longLabel = stringResource(Res.string.title_delete)) { nav.open(Route.Title(item.id)) }) {
        Box(Modifier.fillMaxWidth().aspectRatio(2f / 3f).shadow(10.dp, Tok.RCard).clip(Tok.RCard)) {
            Art(artUrl(base, item.poster?.url, ArtWidth.Small), Modifier.fillMaxWidth().aspectRatio(2f / 3f), hueOf(item.kind), key = item.id, off = item.origin?.offline == true)
            // Still downloading (ADR 0048): its percentage, live.
            rememberArrival(item.id, item.availability, item.arrival)?.let { ArrivalOverlay(it.percent, 52.dp) }
            if (progress != null) ProgressLine(progress, Modifier.align(Alignment.BottomStart))
            // Shared by another ProtoFlix (ADR 0050): whose, as on the web.
            item.origin?.peer_name?.takeIf { it.isNotBlank() }?.let { who ->
                T(
                    if (item.origin?.offline == true) stringResource(Res.string.links_offline, who) else who, Type.Tiny, Color.White,
                    Modifier.align(Alignment.TopEnd).padding(6.dp).clip(Tok.RPill)
                        .background(Color.Black.copy(alpha = 0.62f)).padding(horizontal = 7.dp, vertical = 2.dp),
                    maxLines = 1,
                )
            }
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(item.title, Type.Label, Tok.Text, maxLines = 1)
        subtitle?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 1) }
    }
}

/** A wide picture (still, backdrop) and its title, for what is being watched. */
@Composable
fun WideCard(item: Item, title: String, subtitle: String?, progress: Float?, width: Dp, onClick: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    Column(Modifier.width(width).press(title, onClick = onClick)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).shadow(10.dp, Tok.RCard).clip(Tok.RCard)) {
            Art(artUrl(base, item.backdrop?.url, ArtWidth.Medium), Modifier.fillMaxWidth().aspectRatio(16f / 9f), hueOf(item.kind), key = item.id, off = item.origin?.offline == true)
            rememberArrival(item.id, item.availability, item.arrival)?.let { ArrivalOverlay(it.percent, 44.dp) }
            if (progress != null) ProgressLine(progress, Modifier.align(Alignment.BottomStart))
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(title, Type.Label, Tok.Text, maxLines = 1)
        subtitle?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 1) }
    }
}

/** A titled row that scrolls sideways, as the web's home rows. */
@Composable
fun Shelf(title: String, onMore: (() -> Unit)? = null, content: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(top = Tok.Sp8)) {
        if (onMore == null) T(title, Type.Section, modifier = Modifier.padding(horizontal = Tok.Gutter + 2.dp))
        else {
            // The whole title row opens the page, its chevron says so.
            Row(
                Modifier.padding(horizontal = Tok.Gutter - Tok.Sp2).clip(Tok.RSm).press(title, onClick = onMore).padding(horizontal = Tok.Sp2 + 2.dp, vertical = Tok.Sp1),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                T(title, Type.Section)
                Spacer(Modifier.width(Tok.Sp1))
                Icon(Icons.ChevronRight, size = 20.dp, tint = Tok.TextMuted)
            }
        }
        Spacer(Modifier.height(Tok.Sp3))
        content()
    }
}

@Composable
fun PosterShelf(title: String, items: List<Item>, onMore: (() -> Unit)? = null) {
    if (items.isEmpty()) return
    Shelf(title, onMore) {
        val gone = deletedTitles()
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            itemsIndexed(items.without(gone), key = { _, it -> it.id }) { i, it -> PosterCard(it, Modifier.width(124.dp).rise(i)) }
        }
    }
}
