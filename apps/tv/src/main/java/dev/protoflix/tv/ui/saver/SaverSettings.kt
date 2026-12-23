package dev.protoflix.tv.ui.saver

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.SettingRow
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.artUrl
import dev.protoflix.tv.ui.design.tvPress
import kotlinx.coroutines.launch
import java.time.format.DateTimeFormatter

/** Settings › Display: which screen saver, as pictures of them, then a look at the chosen one. */
@Composable
fun SaverSettings() {
    val store = LocalContext.current.app.store
    val api = LocalSession.current.api
    val scope = rememberCoroutineScope()
    var kind by remember { mutableStateOf(store.saver) }
    val pick = { k: SaverKind -> kind = k; store.saver = k }
    Column(Modifier.padding(bottom = 20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(stringResource(R.string.saver_title), Type.H2)
        T(stringResource(R.string.saver_choice_detail), Type.Body, Tok.TextMuted)
        Row(Modifier.padding(vertical = 8.dp).height(IntrinsicSize.Max), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            SaverCard(kind == SaverKind.Pictures, R.string.saver_pictures, R.string.saver_pictures_detail, "saver:pictures", { pick(SaverKind.Pictures) }) { PicturesThumb() }
            SaverCard(kind == SaverKind.Fireside, R.string.saver_fireside, R.string.saver_fireside_detail, "saver:fireside", { pick(SaverKind.Fireside) }) { HearthThumb(Hearth.Plain) }
            SaverCard(kind == SaverKind.Christmas, R.string.saver_christmas, R.string.saver_christmas_detail, "saver:christmas", { pick(SaverKind.Christmas) }) { HearthThumb(Hearth.Christmas) }
        }
        SettingRow(
            stringResource(R.string.saver_preview),
            detail = stringResource(if (kind.fire) R.string.saver_preview_fire else R.string.saver_preview_detail), key = "saver:preview",
        ) {
            // The fire waits for nothing from the server.
            if (kind.fire) Saver.showing = true
            scope.launch {
                api?.let { Saver.load(it, force = true) }
                Saver.showing = kind == SaverKind.Pictures || Saver.showing
            }
        }
    }
}

@Composable
private fun SaverCard(chosen: Boolean, name: Int, detail: Int, key: String, onClick: () -> Unit, picture: @Composable () -> Unit) {
    Column(
        Modifier.width(376.dp).fillMaxHeight().tvPress(key, radius = 14.dp, grow = 1.03f, onClick = onClick).semantics { role = Role.RadioButton; selected = chosen }
            .clip(Tok.RMd).background(Tok.Surface2),
    ) {
        Box(Modifier.width(376.dp).height(212.dp)) {
            picture()
            if (chosen) Box(Modifier.align(Alignment.TopEnd).padding(14.dp).size(36.dp).clip(CircleShape).background(Tok.Text), contentAlignment = Alignment.Center) { Icon(Icons.Check, 22.dp, Tok.OnContrast) }
        }
        Column(Modifier.padding(horizontal = 22.dp, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(stringResource(name), Type.Title, if (chosen) Tok.Text else Tok.TextSecondary)
            T(stringResource(detail), Type.Small, Tok.TextMuted)
        }
    }
}

@Composable
private fun HearthThumb(hearth: Hearth) = Image(painterResource(hearth.still), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)

/** The other one in small: a picture of the library in the dark, the clock's ring and the time. */
@Composable
private fun PicturesThumb() {
    val base = LocalServerBase.current
    val picture = Saver.scene?.backdrops?.firstOrNull { it.source == "library" }
    Box(Modifier.fillMaxSize().background(Brush.linearGradient(listOf(Color(0xFF2A3340), Color(0xFF0E1013))))) {
        if (picture != null) AsyncImage(artUrl(base, picture.url, 720), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Color.Black.copy(alpha = 0.45f), Color.Black.copy(alpha = 0.85f)))))
        Row(Modifier.align(Alignment.BottomStart).padding(22.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            Box(Modifier.size(42.dp).border(1.5.dp, Color.White.copy(alpha = 0.5f), CircleShape))
            T(rememberNow().format(DateTimeFormatter.ofPattern("HH:mm")), Type.H1.copy(fontSize = 40.sp, lineHeight = 44.sp), Color.White.copy(alpha = 0.94f))
        }
    }
}
