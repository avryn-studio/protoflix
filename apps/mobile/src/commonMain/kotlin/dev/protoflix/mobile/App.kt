package dev.protoflix.mobile

import dev.protoflix.mobile.res.devices_send_address
import dev.protoflix.mobile.res.req_mine
import dev.protoflix.mobile.res.devices_send_tv_app
import dev.protoflix.mobile.res.devices_other_2
import dev.protoflix.mobile.res.devices_other_1
import dev.protoflix.mobile.res.devices_computer_2
import dev.protoflix.mobile.res.devices_computer_1
import dev.protoflix.mobile.res.devices_tv_3
import dev.protoflix.mobile.res.devices_tv_2
import dev.protoflix.mobile.res.devices_tv_1
import dev.protoflix.mobile.res.devices_other
import dev.protoflix.mobile.res.devices_computer
import dev.protoflix.mobile.res.devices_tv
import dev.protoflix.mobile.res.devices_guide
import androidx.compose.foundation.layout.offset
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.res.account_voice_boost_lead
import dev.protoflix.mobile.res.account_styled_subtitles
import dev.protoflix.mobile.res.account_styled_subtitles_lead
import dev.protoflix.mobile.res.account_voice_boost
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.protoflix.core.offline.Kept
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.account_forget_server
import dev.protoflix.mobile.res.admin_downloads
import dev.protoflix.mobile.res.tab_admin
import dev.protoflix.mobile.res.tab_books
import dev.protoflix.mobile.res.update_available
import dev.protoflix.mobile.res.link_4k
import dev.protoflix.mobile.res.link_fhd
import dev.protoflix.mobile.res.link_hd
import dev.protoflix.mobile.res.link_low
import dev.protoflix.mobile.res.link_result
import dev.protoflix.mobile.res.link_test
import dev.protoflix.core.api.books
import dev.protoflix.core.api.tvAppTicketUrl
import dev.protoflix.core.api.Preferences
import dev.protoflix.core.api.WelcomeSpeed
import dev.protoflix.core.api.measureLink
import dev.protoflix.core.api.sendWelcomeSpeed
import dev.protoflix.mobile.res.account_language
import dev.protoflix.mobile.res.account_quick_code
import dev.protoflix.mobile.res.account_quick_code_change
import dev.protoflix.mobile.res.account_quick_code_done
import dev.protoflix.mobile.res.account_quick_code_lead
import dev.protoflix.mobile.res.account_quick_code_set
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.errorMessage
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.text.input.KeyboardType
import org.jetbrains.compose.resources.getString
import dev.protoflix.mobile.res.update_bad_file
import dev.protoflix.mobile.res.update_bad_signer
import dev.protoflix.mobile.res.update_confirm
import dev.protoflix.mobile.res.update_downloading
import dev.protoflix.mobile.res.update_failed
import dev.protoflix.mobile.res.update_install
import dev.protoflix.mobile.res.update_lead
import dev.protoflix.mobile.res.about_tmdb
import dev.protoflix.mobile.res.account_server
import dev.protoflix.mobile.res.away_local
import dev.protoflix.mobile.res.away_public
import dev.protoflix.mobile.res.away_through
import dev.protoflix.mobile.res.away_meet_off
import dev.protoflix.mobile.res.away_no_way
import dev.protoflix.mobile.res.away_not_there
import dev.protoflix.mobile.res.away_key_changed
import dev.protoflix.mobile.res.away_outdated
import dev.protoflix.mobile.res.away_not_possible
import dev.protoflix.core.away.ConnectionPath
import androidx.compose.runtime.collectAsState
import dev.protoflix.mobile.res.account_sign_out
import dev.protoflix.mobile.res.tab_home
import dev.protoflix.mobile.res.tab_movies
import dev.protoflix.mobile.res.tab_search
import dev.protoflix.mobile.res.tab_series
import dev.protoflix.mobile.screens.LocalTitleDeletion
import dev.protoflix.mobile.screens.TitleDeletion
import dev.protoflix.mobile.screens.TitleDeletionHost
import dev.protoflix.mobile.screens.AdminScreen
import dev.protoflix.mobile.screens.DownloadsScreen
import dev.protoflix.mobile.screens.HomeScreen
import dev.protoflix.mobile.screens.LicensesScreen
import dev.protoflix.mobile.res.licenses_title
import dev.protoflix.mobile.screens.KeptPlayerScreen
import dev.protoflix.mobile.screens.LibraryScreen
import dev.protoflix.mobile.screens.PlayerScreen
import dev.protoflix.mobile.screens.SearchScreen
import dev.protoflix.mobile.screens.SignInScreen
import dev.protoflix.mobile.screens.TitleScreen
import dev.protoflix.mobile.music.AlbumScreen
import dev.protoflix.mobile.music.ArtistScreen
import dev.protoflix.mobile.music.MiniPlayer
import dev.protoflix.mobile.music.MusicScreen
import dev.protoflix.mobile.music.NowPlayingSheet
import dev.protoflix.mobile.res.tab_music
import dev.protoflix.mobile.screens.LiveScreen
import dev.protoflix.mobile.screens.MyLibraryScreen
import dev.protoflix.mobile.screens.PhotoViewerScreen
import dev.protoflix.mobile.screens.ClipScreen
import dev.protoflix.mobile.screens.ChannelScreen
import dev.protoflix.mobile.res.history_title
import dev.protoflix.mobile.res.home_list
import dev.protoflix.mobile.res.account_title
import dev.protoflix.mobile.res.mylib_title
import dev.protoflix.mobile.res.tab_live
import dev.protoflix.mobile.surfaces.SurfacePage
import dev.protoflix.mobile.surfaces.surfaceIcon
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalFont
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Nav
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tab
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.forgetReplies
import dev.protoflix.mobile.ui.geist
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.stringResource
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import dev.protoflix.mobile.ui.Motion
import androidx.compose.foundation.layout.size
import androidx.compose.ui.graphics.Color
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.shape.RoundedCornerShape
import dev.protoflix.mobile.ui.sceneTone
import dev.protoflix.mobile.ui.Avatar

/** The whole app, the same on Android and iOS: signing in, then the tabs. */
@Composable
fun App(platform: Platform, session: Session) {
    CompositionLocalProvider(LocalPlatform provides platform, LocalSession provides session, LocalFont provides geist()) {
        Box(Modifier.fillMaxSize().background(Tok.Bg)) {
            if (session.server == null || session.token == null || session.changed) SignInScreen() else Main()
            MoveQuestion()
        }
    }
}

/** Whether the account panel is open. */
private class AccountPanel {
    var open by mutableStateOf(false)
}

@Composable
private fun Main() {
    val session = LocalSession.current
    val nav = remember { Nav() }
    val panel = remember { AccountPanel() }
    val nowPlaying = remember { AccountPanel() }
    val pages = rememberSaveableStateHolder()
    // A page left for good takes its kept state with it: the saved state of the activity does not grow with each visit.
    nav.forget = { pages.removeState(it) }

    LaunchedEffect(session.token) {
        if (session.account == null) {
            try {
                session.api?.me()?.let { session.account = it }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
            }
        }
    }
    // Whether the phone can come home through the boxes, read at each start and sign-in (ADR 0067).
    val platformHere = LocalPlatform.current
    LaunchedEffect(session.token) {
        val api = session.api
        if (session.token != null && api != null) platformHere.learnAway(api)
    }
    // Music has its tab only when the server has some for this account (404 on a server without music). A server
    // that does not answer (restarting) changes nothing: the tabs stay as they were, and "Réessayer" asks again.
    LaunchedEffect(session.token, session.retried) {
        val api = session.api
        if (session.token != null && api != null) answer { api.albums(null, limit = 1).items.isNotEmpty() }?.let { session.hasMusic = it }
    }
    // The books, the same way; and what was read without a network is told as soon as the server answers.
    LaunchedEffect(session.token, session.retried) {
        val api = session.api
        if (session.token != null && api != null) answer { api.books(limit = 1).items.isNotEmpty() }?.let { session.hasBooks = it }
    }
    LaunchedEffect(session.token, session.foreground, session.retried) {
        if (session.token != null && session.foreground) session.books.sync()
    }
    // The account's music on this device (ADR 0057): what another device sends here plays, even with nothing playing.
    val musicPlayer = LocalPlatform.current.music
    LaunchedEffect(session.token, session.account?.id) {
        val api = session.api
        val music = musicPlayer
        val account = session.account?.id
        if (session.token == null || api == null || music == null || account == null) {
            dev.protoflix.mobile.music.ServerMusic.stopListening()
            return@LaunchedEffect
        }
        if (dev.protoflix.core.api.ServerQueue.keepsQueues(api, "${session.server}|$account")) dev.protoflix.mobile.music.ServerMusic.standby(api, music)
    }
    // Live TV has its tab only where the server has channels for this account.
    LaunchedEffect(session.token, session.retried) {
        val api = session.api
        if (session.token != null && api != null) answer { api.channels().isNotEmpty() }?.let { session.hasLive = it }
    }
    // A newer version of the app on its server, asked again each time the app comes back to the front: kept in the
    // background for a day, the app had not seen a version published meanwhile (tried on the Pixel 9 Pro).
    LaunchedEffect(session.token, session.foreground) {
        val api = session.api
        if (session.token != null && api != null && session.foreground) session.updates.check(api)
    }
    // The modules' screens: asked once signed in, and again when the app comes back to the home page.
    LaunchedEffect(session.token, nav.tab) {
        val api = session.api
        if (session.token != null && api != null && (nav.tab == Tab.Home || session.screens.all.isEmpty())) session.screens.refresh(api)
    }
    // Copies move on: a conversion ends, a fetch ends, what was watched offline goes back to the server.
    LaunchedEffect(session.token, session.server) {
        val shelf = session.shelf
        while (true) {
            // In the background the system's download manager goes on alone: the app looks again when it is back.
            snapshotFlow { session.foreground }.first { it }
            try {
                shelf.advance(session.api, session.token, session.accountId)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
            }
            fun moving(items: List<Kept>) = items.any { it.state == Kept.PREPARING || it.state == Kept.FETCHING }
            // A conversion takes minutes and a fetch shows its progress in the system's notification: a look every
            // 15 seconds is enough, and costs the server and the battery five times less than every 3.
            delay(MOVING_POLL_MS)
            if (!moving(shelf.items.value)) {
                // Idle: a minute, or less if a copy is asked meanwhile; what was watched offline waits 20 seconds.
                val wait = if (shelf.items.value.any { it.unsent }) 17_000L else 57_000L
                withTimeoutOrNull(wait) { shelf.items.first { moving(it) } }
            }
        }
    }
    SystemBack(enabled = panel.open || nav.canGoBack) { if (panel.open) panel.open = false else nav.back() }

    // A notification or a home-screen widget touched: the page it is about, or the title to play.
    val opening = session.opening
    LaunchedEffect(opening, session.account) {
        when {
            opening == "downloads" -> nav.open(Route.Downloads(null))
            opening == dev.protoflix.mobile.ui.Openings.PHOTOS -> nav.open(Route.PhotoBackup)
            opening == dev.protoflix.mobile.ui.Openings.MUSIC -> nav.select(Tab.Music)
            opening != null && opening.startsWith("play/") -> dev.protoflix.mobile.ui.Openings.player(opening)?.let { nav.open(it) }
            opening == dev.protoflix.mobile.ui.Openings.REQUESTS -> nav.open(Route.Requests())
            opening != null && opening.startsWith("title/") -> dev.protoflix.mobile.ui.Openings.titleOf(opening)?.let { nav.open(it) }
            opening != null && opening.startsWith("tv/") -> nav.open(Route.Remote(opening.removePrefix("tv/")))
            opening == "server" && session.account?.isAdmin == true -> nav.select(Tab.Admin)
            opening == "server" && session.account == null -> return@LaunchedEffect // who we are is still being read
        }
        if (opening != null) {
            session.opening = null
            panel.open = false
        }
    }

    // A link or a magnet shared to the app: its downloads page, filled in.
    val incoming = session.incoming
    LaunchedEffect(incoming) {
        if (incoming != null) {
            session.incoming = null
            panel.open = false
            nav.open(Route.Downloads(incoming))
        }
    }

    // Deleting a film by a long press on its poster (admin): asked over the screen, said on the page.
    val deletion = remember { TitleDeletion() }
    CompositionLocalProvider(LocalNav provides nav, LocalTitleDeletion provides deletion) {
        val top = nav.top
        if (top is Route.Player) {
            // Full screen, over the tabs; its own page state is not kept once it is left.
            key(top) { PlayerScreen(top) }
            return@CompositionLocalProvider
        }
        if (top is Route.Kept) {
            key(top) { KeptPlayerScreen(top.copyId) }
            return@CompositionLocalProvider
        }
        // A channel, a recording, a photo: full screen too.
        if (top is Route.Channel) {
            key(top) { ChannelScreen(top) }
            return@CompositionLocalProvider
        }
        if (top is Route.Clip) {
            key(top) { ClipScreen(top) }
            return@CompositionLocalProvider
        }
        if (top is Route.BookReader) {
            key(top) { dev.protoflix.mobile.books.BookReaderScreen(top) }
            return@CompositionLocalProvider
        }
        if (top is Route.Photo) {
            key(top) { PhotoViewerScreen(top) }
            return@CompositionLocalProvider
        }
        Column(Modifier.fillMaxSize()) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                pages.SaveableStateProvider(nav.topKey) {
                    when (val route = nav.top) {
                        is Route.Title -> TitleScreen(route.id)
                        is Route.Player, is Route.Kept, is Route.Channel, is Route.Clip, is Route.Photo, is Route.BookReader -> Unit
                        is Route.Book -> dev.protoflix.mobile.books.BookScreen(route.id)
                        Route.MyLibrary -> MyLibraryScreen()
                        Route.PhotoBackup -> dev.protoflix.mobile.screens.PhotoBackupScreen()
                        Route.History -> dev.protoflix.mobile.screens.HistoryScreen()
                        Route.MyList -> dev.protoflix.mobile.screens.MyListScreen()
                        is Route.Requests -> dev.protoflix.mobile.screens.RequestsScreen(route.query)
                        Route.Identify -> dev.protoflix.mobile.screens.IdentifyScreen()
                        Route.Account -> dev.protoflix.mobile.screens.AccountScreen()
                        is Route.Downloads -> DownloadsScreen(route.prefill)
                        Route.Licenses -> LicensesScreen()
                        is Route.Album -> AlbumScreen(route.id, route.playlist)
                        is Route.Artist -> ArtistScreen(route.id)
                        is Route.Person -> dev.protoflix.mobile.screens.PersonScreen(route.id, route.name)
                        is Route.Saga -> dev.protoflix.mobile.screens.SagaScreen(route.id, route.name)
                        is Route.Genre -> LibraryScreen(route.kind, route.name)
                        is Route.YouTube -> dev.protoflix.mobile.music.YouTubePage(route.id)
                        is Route.Surface -> SurfacePage(route.module, route.name, route.label, route.params, route.itemId, back = true)
                        is Route.Remote -> dev.protoflix.mobile.remote.RemoteScreen(route.deviceId)
                        Route.Root -> when (val tab = nav.tab) {
                            Tab.Home -> HomeScreen(onAccount = { panel.open = true })
                            Tab.Movies -> LibraryScreen("movie")
                            Tab.Series -> LibraryScreen("series")
                            Tab.Search -> SearchScreen()
                            Tab.Music -> MusicScreen()
                            Tab.Books -> dev.protoflix.mobile.books.BooksScreen()
                            Tab.Live -> LiveScreen()
                            Tab.Admin -> AdminScreen()
                            is Tab.Module -> SurfacePage(tab.module, tab.name, tab.label, emptyMap(), null, back = false)
                        }
                    }
                }
                // The remote from every main page; the home page has it at its top.
                if (nav.top == Route.Root && nav.tab != Tab.Home) dev.protoflix.mobile.remote.RemoteFab(Modifier.align(Alignment.BottomEnd))
                deletion.notice.Host(Modifier.align(Alignment.BottomCenter))
            }
            val music = LocalPlatform.current.music
            // The remote takes the whole screen: its keys are where the thumb is, not above two bars and the tabs.
            if (nav.top is Route.Remote) return@Column
            if (music != null) MiniPlayer(music) { nowPlaying.open = true }
            dev.protoflix.mobile.remote.RemoteBar()
            TabBar(nav, admin = session.account?.isAdmin == true, music = session.hasMusic, live = session.hasLive, books = session.hasBooks || session.books.shelf.items.collectAsState().value.any { it.key.server == session.server && it.key.account == session.accountId }, modules = session.screens.at(Placement.NAV).filterNot { session.hasMusic && it.module == dev.protoflix.mobile.music.YT_MODULE })
        }
        AccountSheet(panel)
        TitleDeletionHost(deletion)
        // A new version, of the app or (for its admin) of the server: a window offers it once, then « Plus tard ».
        UpdatePromptHost(admin = session.account?.isAdmin == true && session.account?.admin_password_required != true)
        // An important error on the server asks its admin whether to hand the report over (ADR 0053).
        dev.protoflix.mobile.ui.ErrorReportHost(admin = session.account?.isAdmin == true && session.account?.admin_password_required != true)
        // Sending to a TV and driving it (ADR 0044): the picker over the page, and the TVs kept live.
        dev.protoflix.mobile.remote.CastHost()
        dev.protoflix.mobile.remote.CastSync()
        val music = LocalPlatform.current.music
        if (music != null && nowPlaying.open) NowPlayingSheet(music) { nowPlaying.open = false }
    }
}

@Composable
private fun TabBar(nav: Nav, admin: Boolean, music: Boolean, live: Boolean, books: Boolean, modules: List<SurfaceRef>) {
    Column(Modifier.fillMaxWidth().background(Tok.Bg.copy(alpha = 0.97f)).windowInsetsPadding(WindowInsets.navigationBars)) {
        Box(Modifier.fillMaxWidth().height(1.dp).background(Tok.BorderSubtle))
        // The bar scrolls sideways: each tab keeps a thumb's width and its whole label, however many the server adds
        // (live TV, music, modules, administration). With few tabs they share the width.
        BoxWithConstraints(Modifier.fillMaxWidth().height(68.dp)) {
          val tabs = listOf(
                Triple(Tab.Home, Icons.House, stringResource(Res.string.tab_home)),
                Triple(Tab.Movies, Icons.Film, stringResource(Res.string.tab_movies)),
                Triple(Tab.Series, Icons.Tv, stringResource(Res.string.tab_series)),
          ) + listOfNotNull(Triple(Tab.Live, Icons.Radio, stringResource(Res.string.tab_live)).takeIf { live }) + listOf(
                Triple(Tab.Search, Icons.Search, stringResource(Res.string.tab_search)),
          ) + listOfNotNull(Triple(Tab.Music, Icons.Music, stringResource(Res.string.tab_music)).takeIf { music }, Triple(Tab.Books, Icons.Library, stringResource(Res.string.tab_books)).takeIf { books }) + modules.map { s -> Triple(Tab.Module(s.module, s.name, s.label, s.icon), surfaceIcon(s), s.label) } + listOfNotNull(
                // The administration only for those the server lets administer: it checks every route anyway.
                Triple(Tab.Admin, Icons.Server, stringResource(Res.string.tab_admin)).takeIf { admin },
          )
          val each = maxOf(maxWidth / tabs.size, MinTab)
          val scroll = rememberScrollState()
          val density = androidx.compose.ui.platform.LocalDensity.current
          // The chosen tab is brought into view, by the bar itself (a tab chosen from elsewhere too).
          val at = tabs.indexOfFirst { it.first == nav.tab }
          LaunchedEffect(at, each) {
              if (at < 0) return@LaunchedEffect
              val w = with(density) { each.toPx() }
              val left = at * w
              val view = with(density) { maxWidth.toPx() }
              val target = when {
                  left < scroll.value -> left - w * 0.5f
                  left + w > scroll.value + view -> left + w * 1.5f - view
                  else -> return@LaunchedEffect
              }
              scroll.animateScrollTo(target.toInt().coerceIn(0, scroll.maxValue), tween(Motion.Normal, easing = Motion.Cine))
          }
          Row(
              Modifier.fillMaxSize().horizontalScroll(scroll).graphicsLayer { compositingStrategy = androidx.compose.ui.graphics.CompositingStrategy.Offscreen }
                  .drawWithContent {
                      drawContent()
                      // The edges fade where more tabs wait: the bar says it scrolls.
                      val fade = 36.dp.toPx()
                      if (scroll.value > 0) drawRect(
                          Brush.horizontalGradient(0f to Color.Transparent, 1f to Color.Black, startX = scroll.value.toFloat(), endX = scroll.value + fade),
                          topLeft = androidx.compose.ui.geometry.Offset(scroll.value.toFloat(), 0f), size = androidx.compose.ui.geometry.Size(fade, size.height),
                          blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                      )
                      if (scroll.value < scroll.maxValue) {
                          val end = scroll.value + this@BoxWithConstraints.constraints.maxWidth.toFloat()
                          drawRect(
                              Brush.horizontalGradient(0f to Color.Black, 1f to Color.Transparent, startX = end - fade, endX = end),
                              topLeft = androidx.compose.ui.geometry.Offset(end - fade, 0f), size = androidx.compose.ui.geometry.Size(fade, size.height),
                              blendMode = androidx.compose.ui.graphics.BlendMode.DstIn,
                          )
                      }
                  },
          ) {
            for ((tab, icon, label) in tabs) {
                val on = nav.tab == tab
                val ink by animateColorAsState(if (on) Tok.Text else Tok.TextDim, tween(Motion.Normal), label = "tab-ink")
                // The chosen tab: a pill grows behind its icon (Material's active indicator), springing into place.
                val chosen by animateFloatAsState(if (on) 1f else 0f, spring(dampingRatio = 0.62f, stiffness = 520f), label = "tab-pill")
                Column(
                    // As wide as its share, or as its label: a module's name is never cut.
                    Modifier
                        .widthIn(min = each)
                        .fillMaxHeight()
                        .padding(horizontal = 2.dp)
                        .clickable(remember { MutableInteractionSource() }, null, role = Role.Tab) { nav.select(tab) },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Box(
                            Modifier
                                .size(width = 52.dp, height = 32.dp)
                                .graphicsLayer { scaleX = 0.55f + 0.45f * chosen; alpha = chosen }
                                .background(Color.White.copy(alpha = 0.14f), Tok.RPill),
                        )
                        Icon(icon, size = 22.dp, tint = ink)
                    }
                    Spacer(Modifier.height(4.dp))
                    T(label, Type.Caption.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Medium), ink, maxLines = 1)
                }
            }
          }
        }
    }
}

/** The narrowest a tab gets before the bar scrolls: its label still reads whole. */
private val MinTab = 78.dp

/** The account, the server, and the ways out: a panel over the page. */
@Composable
private fun AccountSheet(panel: AccountPanel) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    // A sheet from the bottom edge (Material's bottom sheet): the page dims, the sheet rises on the house curve.
    AnimatedVisibility(panel.open, enter = fadeIn(tween(Motion.Normal)), exit = fadeOut(tween(Motion.Normal))) {
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = 0.62f))
                .clickable(remember { MutableInteractionSource() }, null) { panel.open = false },
            contentAlignment = Alignment.BottomCenter,
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .animateEnterExit(
                        enter = slideInVertically(tween(Motion.Enter, easing = Motion.Cine)) { it },
                        exit = slideOutVertically(tween(Motion.Normal, easing = Motion.In)) { it },
                    )
                    .background(Tok.FloatBg, RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp))
                    .clickable(remember { MutableInteractionSource() }, null) {}
                    .windowInsetsPadding(WindowInsets.navigationBars)
                    .padding(start = Tok.Sp6, end = Tok.Sp6, bottom = Tok.Sp6, top = Tok.Sp3),
            ) {
                // The sheet's handle, as every bottom sheet has.
                Box(Modifier.align(Alignment.CenterHorizontally).size(width = 36.dp, height = 4.dp).background(Color.White.copy(alpha = 0.28f), Tok.RPill))
                Spacer(Modifier.height(Tok.Sp5))
                val account = session.account
                val name = account?.display_name?.ifBlank { null } ?: account?.email.orEmpty()
                // The account's own page: name and colour, a TV to sign in, password, devices.
                val accountNav = LocalNav.current
                val accountLabel = stringResource(Res.string.account_title)
                Row(Modifier.press(accountLabel) { panel.open = false; accountNav.open(Route.Account) }, verticalAlignment = Alignment.CenterVertically) {
                    // The colour the account chose, as on sign-in and the web; else one drawn from its id.
                    Avatar(name, account?.id ?: name, 52.dp, account?.color)
                    Spacer(Modifier.width(Tok.Sp4))
                    Column(Modifier.weight(1f)) {
                        T(name, Type.Title.copy(fontWeight = FontWeight.Bold), maxLines = 1)
                        account?.email?.takeIf { it != account.display_name }?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
                    }
                    Icon(Icons.ChevronRight, size = 20.dp, tint = Tok.TextDim)
                }
                Spacer(Modifier.height(Tok.Sp4))
                // The account's own space: its videos and photos, as the TV's rail offers it.
                run {
                    val nav = LocalNav.current
                    // The list too: the home's row of it goes when it is empty, this way stays.
                    Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                        Button(stringResource(Res.string.home_list), { panel.open = false; nav.open(Route.MyList) }, Modifier.weight(1f), icon = Icons.Bookmark)
                        Button(stringResource(Res.string.history_title), { panel.open = false; nav.open(Route.History) }, Modifier.weight(1f), icon = Icons.History)
                    }
                    Spacer(Modifier.height(Tok.Sp2))
                    if (dev.protoflix.mobile.screens.rememberRequestsOn()) {
                        Button(stringResource(Res.string.req_mine), { panel.open = false; nav.open(Route.Requests()) }, Modifier.fillMaxWidth(), icon = Icons.Hand)
                        Spacer(Modifier.height(Tok.Sp2))
                    }
                    Button(stringResource(Res.string.mylib_title), { panel.open = false; nav.open(Route.MyLibrary) }, Modifier.fillMaxWidth(), icon = Icons.Image)
                    Spacer(Modifier.height(Tok.Sp5))
                }
                T(stringResource(Res.string.account_server), Type.Caption, Tok.TextDim)
                T(session.server.orEmpty(), Type.Body, Tok.TextSecondary, maxLines = 1)
                ConnectionLine()
                UpdateOffer()
                AccountSettings()
                dev.protoflix.mobile.screens.OfflineSettings()
                LinkTest()
                OtherDevices()
                val platform = LocalPlatform.current
                val hasLicenses = remember(platform) { platform.licenses().isNotEmpty() }
                if (hasLicenses) {
                    val nav = LocalNav.current
                    Spacer(Modifier.height(Tok.Sp2))
                    Button(stringResource(Res.string.licenses_title), { panel.open = false; nav.open(Route.Licenses) }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
                }
                Spacer(Modifier.height(Tok.Sp6))
                // Accounts allowed to download, who have no administration tab, reach their queue from here.
                if (account?.mayFetch == true && !account.isAdmin) {
                    val nav = LocalNav.current
                    Button(stringResource(Res.string.admin_downloads), { panel.open = false; nav.open(Route.Downloads(null)) }, Modifier.fillMaxWidth(), icon = Icons.Plus)
                    Spacer(Modifier.height(Tok.Sp2))
                }
                Button(stringResource(Res.string.account_sign_out), {
                    forgetReplies()
                    session.signOut()
                    panel.open = false
                }, Modifier.fillMaxWidth(), kind = ButtonKind.Secondary, icon = Icons.LogOut)
                Spacer(Modifier.height(Tok.Sp2))
                Button(stringResource(Res.string.account_forget_server), {
                    forgetReplies()
                    session.forgetServer(dropCopies = true)
                    panel.open = false
                }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost, icon = Icons.Server)
                // Which build this is, as the TV's About says it: what a bug report needs.
                Spacer(Modifier.height(Tok.Sp5))
                T(listOf("ProtoFlix " + platform.clientVersion, shortCommit(platform.clientCommit)).filter { it.isNotBlank() }.joinToString(" · "),
                    Type.Caption, Tok.TextDim, Modifier.fillMaxWidth(), align = TextAlign.Center)
                Spacer(Modifier.height(Tok.Sp5))
                T(stringResource(Res.string.about_tmdb), Type.Caption, Tok.TextDim, Modifier.fillMaxWidth(), align = TextAlign.Center)
                Spacer(Modifier.height(Tok.Sp3))
                androidx.compose.foundation.Image(androidx.compose.ui.graphics.vector.rememberVectorPainter(dev.protoflix.mobile.ui.TmdbLogo), "TMDB",
                    Modifier.align(Alignment.CenterHorizontally).height(12.dp))
                Spacer(Modifier.height(Tok.Sp3))
                T(dev.protoflix.mobile.ui.TMDB_NOTICE, Type.Caption, Tok.TextDim, Modifier.fillMaxWidth(), align = TextAlign.Center)
            }
        }
    }
}

/** Where the connection to the server goes (ADR 0067): at home, by an open port, or through the boxes, and why not. */
@Composable
private fun ConnectionLine() {
    val flow = LocalPlatform.current.connection ?: return
    val path by flow.collectAsState()
    val text = when (val p = path) {
        ConnectionPath.Unknown -> return
        ConnectionPath.Local -> stringResource(Res.string.away_local)
        ConnectionPath.Public -> stringResource(Res.string.away_public)
        is ConnectionPath.Away -> stringResource(Res.string.away_through, if (p.ipv6) "IPv6" else "IPv4",
            ((p.connectMillis + 50) / 100).let { "${it / 10},${it % 10}" })
        is ConnectionPath.Unreachable -> stringResource(
            when (p.why) {
                ConnectionPath.Why.MeetOff -> Res.string.away_meet_off
                ConnectionPath.Why.NoWay -> Res.string.away_no_way
                ConnectionPath.Why.NotThere -> Res.string.away_not_there
                ConnectionPath.Why.KeyChanged -> Res.string.away_key_changed
                ConnectionPath.Why.Outdated -> Res.string.away_outdated
                ConnectionPath.Why.NotPossible -> Res.string.away_not_possible
            },
        )
    }
    T(text, Type.Caption, Tok.TextDim)
}

/** A commit as people read it: 12 characters, and "-dirty" kept when the build had local changes. */
internal fun shortCommit(commit: String): String =
    if (commit.isBlank()) "" else commit.take(12) + if (commit.endsWith("-dirty")) "-dirty" else ""

/** A newer version on the server: one touch, then Android's own confirmation. */
@Composable
private fun UpdateOffer() {
    val session = LocalSession.current
    val updates = session.updates
    val build = updates.available ?: return
    Spacer(Modifier.height(Tok.Sp4))
    Column(Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RLg).padding(Tok.Sp4)) {
        T(stringResource(Res.string.update_available, build.version_name), Type.Label)
        val step = updates.step
        val line = when (step) {
            is AppUpdates.Step.Downloading -> stringResource(Res.string.update_downloading, (step.fraction * 100).toInt())
            AppUpdates.Step.Confirming -> stringResource(Res.string.update_confirm)
            is AppUpdates.Step.Failed -> stringResource(when (step.reason) { "fingerprint" -> Res.string.update_bad_file; "signer" -> Res.string.update_bad_signer; else -> Res.string.update_failed })
            AppUpdates.Step.Idle -> stringResource(Res.string.update_lead)
        }
        T(line, Type.Small, if (step is AppUpdates.Step.Failed) Tok.Danger else Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp3))
        Button(
            stringResource(Res.string.update_install), { session.api?.let { updates.install(it) } },
            Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Download, busy = step is AppUpdates.Step.Downloading,
        )
    }
}

/** The quick code of this phone, and the account's language: what an account sets for itself. */
@Composable
private fun AccountSettings() {
    val session = LocalSession.current
    val account = session.account ?: return
    val api = session.api ?: return
    val scope = rememberCoroutineScope()
    var editing by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var said by remember { mutableStateOf<String?>(null) }
    val allowed = account.policy?.quick_code_allowed != false
    Spacer(Modifier.height(Tok.Sp4))
    if (allowed) {
        if (!editing) {
            Button(
                stringResource(if (account.has_quick_code) Res.string.account_quick_code_change else Res.string.account_quick_code_set),
                { editing = true; code = ""; said = null }, Modifier.fillMaxWidth(), icon = Icons.Check,
            )
        } else {
            T(stringResource(Res.string.account_quick_code_lead), Type.Small, Tok.TextMuted)
            Spacer(Modifier.height(Tok.Sp2))
            Field(
                stringResource(Res.string.account_quick_code), code,
                { v ->
                    code = v.filter { it.isDigit() }.take(4)
                    if (code.length == 4) {
                        val chosen = code
                        scope.launch {
                            said = try {
                                api.setQuickCode(chosen)
                                session.account = account.copy(has_quick_code = true)
                                editing = false
                                getString(Res.string.account_quick_code_done)
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                errorMessage(e)
                            }
                        }
                    }
                },
                keyboard = KeyboardType.NumberPassword, password = true,
            )
        }
        said?.let { T(it, Type.Caption, Tok.TextMuted) }
        Spacer(Modifier.height(Tok.Sp3))
    }
    T(stringResource(Res.string.account_language), Type.Caption, Tok.TextDim)
    Spacer(Modifier.height(Tok.Sp1))
    Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        listOf("fr" to "Français", "en" to "English").forEach { (tag, name) ->
            val on = (account.locale ?: "fr").startsWith(tag)
            T(
                name, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                Modifier.clip(Tok.RPill).background(if (on) Tok.Text else Tok.Surface2)
                    .clickable(enabled = !on, role = Role.RadioButton) {
                        scope.launch { runCatching { api.setLocale(tag) }.getOrNull()?.let { session.account = it } }
                    }.padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                maxLines = 1,
            )
        }
    }
    ServerPlaybackSwitches()
}

/**
 * The account's switches the server applies when it converts: "Voix renforcée" (dialogues 3 dB louder when 5.1 or 7.1
 * sound comes down to stereo, for a phone's speakers or earphones) and "Sous-titres stylés" (ASS drawn into the picture,
 * on unless turned off). Said at once, sent behind; put back if the server refuses.
 */
@Composable
private fun ServerPlaybackSwitches() {
    val api = LocalSession.current.api ?: return
    val prefs = rememberLoad("me:preferences") { api.preferences() }
    val read = (prefs.state as? Load.Ready)?.value ?: return
    PrefSwitch(Res.string.account_voice_boost, Res.string.account_voice_boost_lead, read.voice_boost == true, read, prefs.retry) {
        read.copy(voice_boost = it)
    }
    PrefSwitch(Res.string.account_styled_subtitles, Res.string.account_styled_subtitles_lead, read.burn_styled_subtitles != false, read, prefs.retry) {
        read.copy(burn_styled_subtitles = it)
    }
}

@Composable
private fun PrefSwitch(label: StringResource, lead: StringResource, value: Boolean, read: Preferences, reload: () -> Unit, change: (Boolean) -> Preferences) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var on by remember(read) { mutableStateOf(value) }
    Spacer(Modifier.height(Tok.Sp4))
    Row(
        Modifier.fillMaxWidth().clip(Tok.RLg).clickable(role = Role.Switch, onClickLabel = stringResource(label)) {
            val was = on
            on = !was
            scope.launch {
                val ok = runCatching { api.savePreferences(change(!was)) }.isSuccess
                if (!ok) on = was
                reload()
            }
        }.padding(vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            T(stringResource(label), Type.Label)
            T(stringResource(lead), Type.Caption, Tok.TextMuted)
        }
        Spacer(Modifier.width(Tok.Sp3))
        // A switch drawn as the house's pills: white when on.
        val knob by animateFloatAsState(if (on) 1f else 0f, tween(Motion.Fast, easing = Motion.Cine), label = "voice")
        Box(Modifier.size(width = 46.dp, height = 28.dp).clip(Tok.RPill).background(if (on) Color.White else Tok.Surface3).padding(3.dp)) {
            Box(Modifier.offset(x = 18.dp * knob).size(22.dp).background(if (on) Color.Black else Tok.TextSecondary, Tok.RPill))
        }
    }
}

/**
 * "Test my connection" (ADR 0040): what the link to the server allows, in words, kept by the server when its welcome
 * module is on, for the administrator to see.
 */
@Composable
private fun LinkTest() {
    val session = LocalSession.current
    val api = session.api ?: return
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var said by remember { mutableStateOf<String?>(null) }
    Spacer(Modifier.height(Tok.Sp3))
    Button(stringResource(Res.string.link_test), {
        busy = true
        said = null
        scope.launch {
            said = try {
                val m = api.measureLink()
                runCatching { api.sendWelcomeSpeed(WelcomeSpeed(m.downBps, m.rttMs, "phone")) }
                val mbps = m.downBps / 1_000_000
                val allows = getString(
                    when {
                        m.downBps >= 40_000_000 -> Res.string.link_4k
                        m.downBps >= 12_000_000 -> Res.string.link_fhd
                        m.downBps >= 5_000_000 -> Res.string.link_hd
                        else -> Res.string.link_low
                    },
                )
                getString(Res.string.link_result, mbps, m.rttMs, allows)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                errorMessage(e)
            }
            busy = false
        }
    }, Modifier.fillMaxWidth(), icon = Icons.Download, busy = busy)
    said?.let { T(it, Type.Small, Tok.TextSecondary) }
}

/**
 * The guide of the welcome (ADR 0040), for the account's other screens: the TV (its app from this server, then its
 * code entered here), a computer (the browser), the rest. With the server's address, to send.
 */
@Composable
private fun OtherDevices() {
    val session = LocalSession.current
    val api = session.api ?: return
    val platform = LocalPlatform.current
    var open by remember { mutableStateOf(false) }
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.devices_guide), { open = true }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost, icon = Icons.Tv)
    if (!open) return
    var device by remember { mutableStateOf("tv") }
    val address = session.server.orEmpty()
    dev.protoflix.mobile.screens.BottomSheet({ open = false }) {
        T(stringResource(Res.string.devices_guide), Type.Heading)
        Spacer(Modifier.height(Tok.Sp4))
        Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            for ((d, label) in listOf("tv" to Res.string.devices_tv, "computer" to Res.string.devices_computer, "other" to Res.string.devices_other)) {
                Button(stringResource(label), { device = d }, Modifier.weight(1f), kind = if (device == d) ButtonKind.Contrast else ButtonKind.Secondary)
            }
        }
        Spacer(Modifier.height(Tok.Sp4))
        val steps = when (device) {
            "tv" -> listOf(Res.string.devices_tv_1, Res.string.devices_tv_2, Res.string.devices_tv_3)
            "computer" -> listOf(Res.string.devices_computer_1, Res.string.devices_computer_2)
            else -> listOf(Res.string.devices_other_1, Res.string.devices_other_2)
        }
        steps.forEachIndexed { i, s ->
            Row(Modifier.padding(vertical = Tok.Sp1)) {
                T("${i + 1}.", Type.Body, Tok.TextMuted, Modifier.width(24.dp))
                T(stringResource(s), Type.Body, Tok.TextSecondary)
            }
        }
        Spacer(Modifier.height(Tok.Sp4))
        T(stringResource(Res.string.account_server), Type.Caption, Tok.TextDim)
        T(address, Type.Body, Tok.Text, Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3), maxLines = 2)
        Spacer(Modifier.height(Tok.Sp4))
        // The TV's app sent to oneself (a mail opened on the TV, a message), else the address alone.
        val scope = rememberCoroutineScope()
        var asking by remember { mutableStateOf(false) }
        Button(stringResource(if (device == "tv") Res.string.devices_send_tv_app else Res.string.devices_send_address), {
            if (device != "tv") platform.share(address)
            else if (!asking) {
                asking = true
                scope.launch {
                    // Without an address of its own, the server's: the TV's browser signs in there first.
                    val app = try {
                        api.tvAppTicketUrl()
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        null
                    }
                    asking = false
                    platform.share(app ?: address)
                }
            }
        }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
    }
}

/** How often copies on their way are looked at, while the app is on screen. */
private const val MOVING_POLL_MS = 15_000L

/**
 * Whether the server has something, from [ask]: false when it says no (an error it gives, as a 404 on a server
 * without music), null when it could not be asked (unreachable, or failing while it restarts).
 */
private suspend fun answer(ask: suspend () -> Boolean): Boolean? = try {
    ask()
} catch (e: kotlinx.coroutines.CancellationException) {
    throw e
} catch (e: dev.protoflix.core.api.ApiError) {
    if (e.status in 400..499) false else null
} catch (_: Exception) {
    null
}
