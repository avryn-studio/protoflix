package dev.protoflix.mobile.music

import dev.protoflix.mobile.res.lyrics_source
import dev.protoflix.core.api.ytLyrics
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Lyrics
import dev.protoflix.core.api.lyrics
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.lyrics_none
import dev.protoflix.mobile.res.lyrics_title
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource

/**
 * A song's lyrics (ADR 0057, lot 6): synced ones follow the song, the line sung lit and kept in the middle, a touch
 * on a line going there; plain ones are only read.
 */
@Composable
fun LyricsSheet(api: Api, music: MusicPlayer, trackId: String, close: () -> Unit) {
    var lyrics by remember(trackId) { mutableStateOf<Lyrics?>(null) }
    var loaded by remember(trackId) { mutableStateOf(false) }
    LaunchedEffect(trackId) {
        // A song only passing has YouTube Music's lyrics, never synced (module 1.0.11).
        lyrics = runCatching { if (trackId.startsWith(YT_SONG)) api.ytLyrics(trackId.removePrefix(YT_SONG)) else api.lyrics(trackId) }.getOrNull()
        loaded = true
    }
    var at by remember { mutableIntStateOf(-1) }
    val list = rememberLazyListState()
    LaunchedEffect(lyrics) {
        val l = lyrics ?: return@LaunchedEffect
        while (l.synced) {
            val now = l.lineAt(music.positionMs())
            if (now != at) {
                at = now
                if (now >= 0) list.animateScrollToItem((now - 3).coerceAtLeast(0))
            }
            delay(250)
        }
    }
    dev.protoflix.mobile.screens.BottomSheet(close) {
        T(stringResource(Res.string.lyrics_title), Type.Heading)
        Spacer(Modifier.height(Tok.Sp4))
        val l = lyrics
        when {
            !loaded -> Spinner()
            l == null || l.lines.isEmpty() -> T(stringResource(Res.string.lyrics_none), Type.Body, Tok.TextMuted)
            else -> LazyColumn(Modifier.fillMaxWidth().heightIn(max = 480.dp), state = list) {
                // The provider YouTube Music names is cited under them.
                if (l.source.isNotBlank() && l.source != "lrc" && l.source != "txt") item(key = "source") {
                    T(stringResource(Res.string.lyrics_source, l.source), Type.Caption, Tok.TextMuted, Modifier.padding(bottom = Tok.Sp2))
                }
                itemsIndexed(l.lines) { i, line ->
                    val colour = when {
                        !l.synced -> Tok.Text
                        i == at -> Tok.Text
                        i < at -> Tok.TextDim
                        else -> Tok.TextMuted
                    }
                    val m = line.at_ms
                    T(
                        line.text.ifEmpty { " " }, if (l.synced && i == at) Type.Title else Type.Body, colour,
                        Modifier.fillMaxWidth()
                            .then(if (l.synced && m != null) Modifier.clickable(role = Role.Button) { music.seekTo(m) } else Modifier)
                            .padding(vertical = Tok.Sp1),
                    )
                }
            }
        }
    }
}
