package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Download
import dev.protoflix.core.api.DownloadRequest
import dev.protoflix.core.api.Library
import dev.protoflix.core.api.addDownload
import dev.protoflix.core.api.classifyAlbum
import dev.protoflix.core.api.classifyDownload
import dev.protoflix.core.api.downloadSource
import dev.protoflix.core.api.downloads
import dev.protoflix.core.api.libraries
import dev.protoflix.core.api.pauseDownload
import dev.protoflix.core.api.removeDownload
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.dl_add
import dev.protoflix.mobile.res.dl_album
import dev.protoflix.mobile.res.dl_artist
import dev.protoflix.mobile.res.dl_choice
import dev.protoflix.mobile.res.dl_classified
import dev.protoflix.mobile.res.dl_file_album
import dev.protoflix.mobile.res.dl_is_film
import dev.protoflix.mobile.res.dl_is_series
import dev.protoflix.mobile.res.dl_tmdb
import dev.protoflix.mobile.res.dl_which_album
import dev.protoflix.mobile.res.dl_added
import dev.protoflix.mobile.res.dl_caching
import dev.protoflix.mobile.res.dl_completed
import dev.protoflix.mobile.res.dl_destination
import dev.protoflix.mobile.res.dl_downloading
import dev.protoflix.mobile.res.dl_slowed
import dev.protoflix.mobile.res.dl_error_host_busy
import dev.protoflix.mobile.res.dl_error_no_source
import dev.protoflix.mobile.res.dl_source_limits
import dev.protoflix.mobile.res.dl_try_now
import dev.protoflix.mobile.res.dl_waits_for_host
import dev.protoflix.mobile.ui.epochOf
import dev.protoflix.mobile.ui.hourMinute
import dev.protoflix.mobile.res.dl_empty
import dev.protoflix.mobile.res.dl_error_debrid
import dev.protoflix.mobile.res.dl_error_destination
import dev.protoflix.mobile.res.dl_error_disabled
import dev.protoflix.mobile.res.dl_error_link
import dev.protoflix.mobile.res.dl_error_not_media
import dev.protoflix.mobile.res.dl_error_tmdb
import dev.protoflix.mobile.res.dl_error_torrents
import dev.protoflix.mobile.res.dl_extracting
import dev.protoflix.mobile.res.dl_failed
import dev.protoflix.mobile.res.dl_importing
import dev.protoflix.mobile.res.dl_invalid
import dev.protoflix.mobile.res.dl_link
import dev.protoflix.mobile.res.dl_pause
import dev.protoflix.mobile.res.dl_paused
import dev.protoflix.mobile.res.dl_queued
import dev.protoflix.mobile.res.dl_remove
import dev.protoflix.mobile.res.dl_remove_detail
import dev.protoflix.mobile.res.dl_resume
import dev.protoflix.mobile.res.dl_title
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.errorText
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/**
 * The server's download queue (ADR 0017): the account's own, every one for an administrator. A link or a magnet
 * comes typed, pasted, or shared to the app from another one ([prefill]). The server fetches; the phone only asks.
 */
@Composable
fun DownloadsScreen(prefill: String?) {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val notice = remember { Notice() }
    var list by remember { mutableStateOf<List<Download>?>(null) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var targets by remember { mutableStateOf<List<Library>>(emptyList()) }
    var target by remember { mutableStateOf<String?>(null) }
    var link by remember(prefill) { mutableStateOf(prefill.orEmpty()) }
    var busy by remember { mutableStateOf(false) }
    var reload by remember { mutableIntStateOf(0) }
    var removing by remember { mutableStateOf<Download?>(null) }

    LaunchedEffect(Unit) {
        val admin = session.account?.isAdmin == true
        targets = runCatching { api.libraries() }.getOrDefault(emptyList())
            .filter { (admin || it.accepts_downloads) && it.kind in setOf("movies", "series", "music", "personal") }
        if (target == null) target = targets.firstOrNull()?.id
    }
    LaunchedEffect(reload) {
        while (true) {
            try {
                list = api.downloads()
                failure = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failure = e
            }
            delay(3000)
        }
    }

    fun act(run: suspend () -> String?) {
        scope.launch {
            try {
                run()?.let(notice::show)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice.show(downloadError(e))
            }
            reload++
        }
    }

    val source = downloadSource(link)
    val add: () -> Unit = {
        if (source != null && !busy) {
            busy = true
            act {
                try {
                    api.addDownload(DownloadRequest(source, destination_library_id = target))
                    link = ""
                    getString(Res.string.dl_added)
                } finally {
                    busy = false
                }
            }
        }
    }

    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
            item(key = "head") {
                Row(Modifier.fillMaxWidth().padding(start = Tok.Sp2, end = Tok.Gutter, top = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                    IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                    T(stringResource(Res.string.dl_title), Type.Title)
                }
            }
            item(key = "add") {
                Column(Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3)) {
                    Field(
                        stringResource(Res.string.dl_link), link, { link = it }, keyboard = KeyboardType.Uri, ime = ImeAction.Done, onDone = add,
                        placeholder = "https://… · magnet:?…",
                        error = if (link.isNotBlank() && source == null) stringResource(Res.string.dl_invalid) else null,
                    )
                    if (targets.size > 1) {
                        Spacer(Modifier.height(Tok.Sp3))
                        T(stringResource(Res.string.dl_destination), Type.Small, Tok.TextSecondary)
                        Spacer(Modifier.height(Tok.Sp2))
                        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                            targets.forEach { l ->
                                val on = l.id == target
                                T(
                                    l.name, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
                                    Modifier.background(if (on) Tok.Text else Tok.Surface2, Tok.RPill).clickable(role = Role.RadioButton) { target = l.id }
                                        .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                                    maxLines = 1,
                                )
                            }
                        }
                    }
                    Spacer(Modifier.height(Tok.Sp4))
                    Button(stringResource(Res.string.dl_add), add, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Plus, enabled = source != null, busy = busy)
                }
            }
            val l = list
            when {
                l == null -> item(key = "wait") { failure?.let { T(errorText(it), Type.Body, Tok.TextSecondary, Modifier.padding(Tok.Gutter)) } }
                l.isEmpty() -> item(key = "empty") { T(stringResource(Res.string.dl_empty), Type.Body, Tok.TextMuted, Modifier.padding(Tok.Gutter)) }
                else -> items(l, key = { it.id }) { d ->
                    DownloadRow(
                        d, session.server.orEmpty(),
                        onPause = { act { api.pauseDownload(d.id, pause = d.state != "paused"); null } }, onRemove = { removing = d },
                        onTryNow = { act { api.pauseDownload(d.id, pause = false); null } },
                        onClassify = { kind, tmdb ->
                            act {
                                try {
                                    api.classifyDownload(d.id, kind, tmdb)
                                    getString(Res.string.dl_classified)
                                } catch (e: ApiError) {
                                    // The only thing typed here: the TMDB id. The question stays, to answer again.
                                    if (e.code == "validation_failed") getString(Res.string.dl_error_tmdb) else throw e
                                }
                            }
                        },
                        onAlbum = { artist, album -> act { api.classifyAlbum(d.id, artist, album); getString(Res.string.dl_classified) } },
                    )
                }
            }
        }
        notice.Host(Modifier.align(Alignment.BottomCenter))
        removing?.let { d ->
            Confirm(
                stringResource(Res.string.dl_remove), stringResource(Res.string.dl_remove_detail, d.name), stringResource(Res.string.dl_remove),
                onConfirm = { act { api.removeDownload(d.id); null } }, onDismiss = { removing = null },
            )
        }
    }
}

private fun stateText(state: String): StringResource = when (state) {
    "queued" -> Res.string.dl_queued
    "caching" -> Res.string.dl_caching
    "downloading" -> Res.string.dl_downloading
    "paused" -> Res.string.dl_paused
    "extracting" -> Res.string.dl_extracting
    "importing" -> Res.string.dl_importing
    "completed" -> Res.string.dl_completed
    else -> Res.string.dl_failed
}

/** A download's failure the app can explain, by the server's code; null for the others. */
private fun failureText(code: String?): StringResource? = when (code) {
    "module_disabled" -> Res.string.dl_error_disabled
    "torrents_unavailable" -> Res.string.dl_error_torrents
    "debrid_not_linked", "debrid_token_expired", "debrid_not_premium", "debrid_refused" -> Res.string.dl_error_debrid
    "debrid_host_busy" -> Res.string.dl_error_host_busy
    "debrid_no_source" -> Res.string.dl_error_no_source
    "link_dead", "link_refused", "not_a_file" -> Res.string.dl_error_link
    "not_media" -> Res.string.dl_error_not_media
    "destination_not_allowed" -> Res.string.dl_error_destination
    else -> null
}

/** The server's refusals that a phone can explain; the rest as everywhere else. */
private suspend fun downloadError(e: Exception): String =
    failureText((e as? ApiError)?.code)?.let { getString(it) } ?: errorMessage(e)

/**
 * A download: the work it is when the server knows (what its file became, else what its name named, with its picture),
 * where it stands, and the answer to its question when it waits for one: film or series, or which album.
 */
@Composable
private fun DownloadRow(
    d: Download,
    base: String,
    onPause: () -> Unit,
    onRemove: () -> Unit,
    onTryNow: () -> Unit,
    onClassify: (kind: String, tmdb: String) -> Unit,
    onAlbum: (artist: String, album: String) -> Unit,
) {
    Column(
        Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter, vertical = 4.dp).background(Tok.Surface1, Tok.RLg)
            .border(1.dp, Tok.BorderSubtle, Tok.RLg).padding(Tok.Sp4),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            // Not recognised yet: a plain ground, never a picture that would pass for a work.
            Art(artUrl(base, d.picture, ArtWidth.Small), Modifier.size(96.dp, 54.dp).clip(Tok.RMd))
            Spacer(Modifier.width(Tok.Sp3))
            Column(Modifier.weight(1f)) {
                val title = d.workTitle
                T(title ?: d.name.ifEmpty { "—" }, Type.Label, maxLines = 2)
                if (title != null && d.name.isNotEmpty()) T(d.name, Type.Caption, Tok.TextMuted, maxLines = 1)
                val parts = buildList {
                    add(
                        when {
                            d.needsChoice -> stringResource(Res.string.dl_choice)
                            d.needsAlbum -> stringResource(Res.string.dl_which_album)
                            d.slowed -> stringResource(Res.string.dl_slowed)
                            else -> stringResource(stateText(d.state))
                        },
                    )
                    d.bytes_total?.let { add(bytes(it)) }
                    if (d.state == "downloading" && d.rate_bps > 0) add("${bytes(d.rate_bps)}/s")
                    d.eta_ms?.takeIf { d.state == "downloading" && it > 0 }?.let { add(duration(it)) }
                }
                T(parts.joinToString(" · "), Type.Caption, if (d.state == "failed") Tok.Danger else Tok.TextMuted, maxLines = 1)
                d.source_connections?.takeIf { !d.slowed }?.let { T(stringResource(Res.string.dl_source_limits, it), Type.Caption, Tok.TextSecondary, maxLines = 2) }
                // Its host has no server at the debrid provider: it waits, and says until when.
                val again = epochOf(d.retry_at)
                if (again != null) {
                    T(stringResource(Res.string.dl_waits_for_host, d.hoster ?: "Mega-Debrid", hourMinute(again)), Type.Caption, Tok.TextSecondary, maxLines = 3)
                }
                if (d.state == "failed") {
                    val why = failureText(d.error?.code)
                    if (why != null) T(stringResource(why), Type.Caption, Tok.TextSecondary, maxLines = 2)
                }
            }
            if (d.retry_at != null) IconButton(Icons.RotateCcw, stringResource(Res.string.dl_try_now), onTryNow)
            if (d.state in setOf("queued", "caching", "downloading", "paused") && !d.needsChoice && !d.needsAlbum) {
                IconButton(if (d.state == "paused") Icons.Play else Icons.Pause, stringResource(if (d.state == "paused") Res.string.dl_resume else Res.string.dl_pause), onPause)
            }
            if (d.state != "importing") IconButton(Icons.X, stringResource(Res.string.dl_remove), onRemove)
        }
        val fraction = if (d.state == "caching") d.cached_ratio else d.progress
        if (d.state != "completed" && d.state != "failed" && fraction != null) {
            Spacer(Modifier.height(Tok.Sp3))
            ProgressLine(fraction.toFloat())
        }
        if (d.needsChoice) ChoiceAnswer(d.id, onClassify)
        if (d.needsAlbum) AlbumAnswer(d, onAlbum)
    }
}

/** « Film or series? »: two buttons, and the work's TMDB id or link if one wants to give it (empty: skipped). */
@Composable
private fun ChoiceAnswer(id: String, onClassify: (kind: String, tmdb: String) -> Unit) {
    var tmdb by remember(id) { mutableStateOf("") }
    Spacer(Modifier.height(Tok.Sp3))
    Field(stringResource(Res.string.dl_tmdb), tmdb, { tmdb = it }, keyboard = KeyboardType.Uri, ime = ImeAction.Done)
    Spacer(Modifier.height(Tok.Sp3))
    Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        Button(stringResource(Res.string.dl_is_film), { onClassify("movie", tmdb) }, Modifier.weight(1f), icon = Icons.Film)
        Button(stringResource(Res.string.dl_is_series), { onClassify("series", tmdb) }, Modifier.weight(1f), icon = Icons.Tv)
    }
}

/** « Which album? »: starts from what the server proposes (the tracks' tags, the name); the artist may stay empty. */
@Composable
private fun AlbumAnswer(d: Download, onAlbum: (artist: String, album: String) -> Unit) {
    val hint = d.album_hint
    var artist by remember(d.id, hint) { mutableStateOf(hint?.artist.orEmpty()) }
    var album by remember(d.id, hint) { mutableStateOf(hint?.album.orEmpty()) }
    Spacer(Modifier.height(Tok.Sp3))
    Field(stringResource(Res.string.dl_artist), artist, { artist = it })
    Spacer(Modifier.height(Tok.Sp3))
    Field(stringResource(Res.string.dl_album), album, { album = it }, ime = ImeAction.Done, onDone = { if (album.isNotBlank()) onAlbum(artist, album) })
    Spacer(Modifier.height(Tok.Sp3))
    Button(stringResource(Res.string.dl_file_album), { onAlbum(artist, album) }, Modifier.fillMaxWidth(), icon = Icons.Music, enabled = album.isNotBlank())
}
