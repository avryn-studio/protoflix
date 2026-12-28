package dev.protoflix.tv.ui

import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.books
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.tv.R
import dev.protoflix.tv.data.AppUpdate
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.ui.design.BrandMark
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.surfaces.surfaceIcon

private data class RailItem(val screen: Screen, val icon: ImageVector, val label: Int = 0, val text: String? = null)

/*
 * The web's icon rail. It sits over the page and opens when focus enters it, with
 * labels and a shade under them. Opening moves one layer only: the page never reflows.
 */
@Composable
fun Rail(current: Screen) {
    val nav = LocalNav.current
    val session = LocalSession.current
    val fx = LocalEffects.current
    // The entry shows as soon as there is a channel to watch. A server without its TV modules, or an account
    // without the right, refuses the list (403): the load fails and the entry stays away.
    // A server that says no live TV module is on is not asked for channels at all.
    val channels by rememberLoad("channels") { if (ServerModules.liveTv == false) emptyList() else session.api!!.channels() }
    val hasTv = ServerModules.liveTv != false && (channels as? Load.Ready)?.value?.isNotEmpty() == true
    // Ma bibliothèque once the account sent something to its space, videos or photos. An older server refuses: no entry.
    val space by rememberLoad("mylibrary:any") {
        Presence.of("mylibrary") {
            val api = session.api!!
            api.myLibrary().library_id != null || api.photos(null, limit = 1).total > 0
        }
    }
    val hasSpace = (space as? Load.Ready)?.value == true
    // Musique once the server serves music and this account has albums; a server without it answers 404.
    val music by rememberLoad("music:any") { Presence.of("music") { session.api!!.albums(null, limit = 1).total > 0 } }
    val hasMusic = (music as? Load.Ready)?.value == true

    // Livres once the server has books for this account.
    val books by rememberLoad("books:any") { Presence.of("books") { session.api!!.books(limit = 1).total > 0 } }
    val hasBooks = (books as? Load.Ready)?.value == true

    val items = buildList {
        add(RailItem(Screen.Search, Icons.Search, R.string.nav_search))
        add(RailItem(Screen.Home, Icons.House, R.string.nav_home))
        add(RailItem(Screen.Browse("movie"), Icons.Clapperboard, R.string.nav_movies))
        add(RailItem(Screen.Browse("series"), Icons.Tv, R.string.nav_series))
        if (hasTv) add(RailItem(Screen.Live, Icons.Radio, R.string.nav_live))
        if (hasMusic) add(RailItem(Screen.Music, Icons.Music, R.string.nav_music))
        if (hasBooks) add(RailItem(Screen.Books, dev.protoflix.tv.ui.books.BookIcons.Library, R.string.tab_books))
        add(RailItem(Screen.MyList, Icons.Bookmark, R.string.nav_my_list))
        if (hasSpace) add(RailItem(Screen.MyLibrary, Icons.FolderLock, R.string.nav_my_library))
        // The modules' pages the administrator shows on the TV, in the server's order, before the settings.
        ModuleSurfaces.at(Placement.NAV).forEach { s -> add(RailItem(Screen.Surface(s.module, s.name, s.label), surfaceIcon(s.icon, s.icon_paths), text = s.label)) }
        add(RailItem(Screen.Settings, Icons.Settings, R.string.nav_settings))
    }

    val openState = LocalRailOpen.current
    var open by openState
    val width by animateDpAsState(if (open) 360.dp else Tok.RailWidth, tween(fx.dur(Tok.Dur), easing = Tok.EaseCine), label = "rail")
    val shade by animateFloatAsState(if (open) 1f else 0f, tween(fx.dur(Tok.Dur)), label = "shade")
    val active = LocalRailFocus.current
    val memory = LocalFocusMemory.current

    Box(
        Modifier
            .fillMaxHeight()
            .width(width)
            .drawBehind {
                if (shade > 0f) drawRect(
                    Brush.horizontalGradient(
                        0f to Tok.Bg.copy(alpha = shade),
                        (size.width / (size.width + 220f)) to Tok.Bg.copy(alpha = 0.97f * shade), // opaque under the labels: the page showed through
                        1f to Color.Transparent,
                        endX = size.width + 220f,
                    ),
                    size = size.copy(width = size.width + 220f),
                )
            }
            .onFocusChanged { open = it.hasFocus }
            .onPreviewKeyEvent { e ->
                // Right, or Back, returns to the page exactly where it was left.
                if (e.type == KeyEventType.KeyDown && open && (e.key == Key.DirectionRight || e.key == Key.Back)) memory.restore() else false
            }
            // Entered on the page shown, not on the entry that happens to stand level with what was in focus.
            .focusProperties { onEnter = { if (requestedFocusDirection == FocusDirection.Left) runCatching { active.requestFocus() } } }
            .focusGroup(),
    ) {
        Column(Modifier.fillMaxHeight().padding(top = 36.dp, bottom = Tok.SafeY)) {
            Box(Modifier.padding(start = 34.dp).height(44.dp)) {
                if (open) BrandMark(size = 28.dp) else Icon(dev.protoflix.tv.ui.design.SolidIcons.Play, 28.dp, Tok.Accent)
            }
            Spacer(Modifier.height(48.dp))
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                items.forEachIndexed { i, item ->
                    val selected = item.screen == current
                    // The rail's ends are its ends: only right leaves it, never a press past the last entry.
                    val ends = Modifier.focusProperties {
                        if (i == 0) up = FocusRequester.Cancel
                        if (i == items.lastIndex && !MusicPlayback.active) down = FocusRequester.Cancel
                    }
                    RailButton(item, selected, open, if (selected) ends.focusRequester(active) else ends) { if (selected) { nav.toMusicPlaying(); memory.restore() } else nav.tab(item.screen) }
                }
                RailNow(open)
            }
        }
    }
}

/**
 * What plays, the last entry of the rail on every page: its cover, and its title once the rail is open. OK opens the
 * player, without going through the music page.
 */
@Composable
private fun RailNow(open: Boolean) {
    val c = MusicPlayback.controller ?: return
    val a = MusicPlayback.album ?: return
    val nav = LocalNav.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    Row(
        Modifier.focusProperties { down = FocusRequester.Cancel }.padding(horizontal = 16.dp).padding(top = 6.dp).fillMaxWidth().height(64.dp)
            .focusRing({ focused }, 32.dp).clip(Tok.RPill)
            .background(if (focused) Color.White.copy(alpha = 0.12f) else Color.Transparent)
            .clickable(interaction, indication = null) { nav.push(Screen.MusicPlayer(a.id, -1, MusicPlayback.fromPlaylist)) }
            .padding(start = 9.dp, end = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(13.dp),
    ) {
        Box(Modifier.size(46.dp).clip(Tok.RSm).background(Tok.Surface3)) {
            dev.protoflix.tv.ui.design.Artwork(a.cover_url, a.id, dev.protoflix.tv.ui.design.ArtWidth.Large, Modifier.fillMaxSize())
        }
        if (open) Column {
            T(stringResource(if (c.playing || c.waiting) R.string.music_now else R.string.music_paused), Type.Badge, Tok.TextMuted, maxLines = 1)
            T(c.current?.title.orEmpty(), Type.Label, maxLines = 1)
        }
    }
}

@Composable
private fun RailButton(item: RailItem, selected: Boolean, open: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    Row(
        modifier
            .padding(horizontal = 16.dp)
            .fillMaxWidth()
            .height(64.dp)
            .focusRing({ focused }, 32.dp)
            .clip(Tok.RPill)
            .background(if (selected || focused) Color.White.copy(alpha = 0.12f) else Color.Transparent)
            .clickable(interaction, indication = null, onClick = onClick)
            .padding(start = 18.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        val tint = if (focused || selected) Tok.Text else Tok.TextMuted
        Box {
            Icon(item.icon, 28.dp, tint)
            // A newer app waits on the server: a dot on Réglages says so, without a word on any other page.
            // Music plays elsewhere in the app: a dot on Musique leads back to it.
            if (item.screen == Screen.Music && MusicPlayback.active) {
                Box(Modifier.align(Alignment.TopEnd).size(10.dp).clip(Tok.RPill).background(Tok.Success))
            }
            if (item.screen == Screen.Settings && AppUpdate.available != null) {
                Box(Modifier.align(Alignment.TopEnd).size(10.dp).clip(Tok.RPill).background(Tok.Accent))
            }
        }
        if (open) T(item.text ?: stringResource(item.label), Type.Label, tint, maxLines = 1)
    }
}
