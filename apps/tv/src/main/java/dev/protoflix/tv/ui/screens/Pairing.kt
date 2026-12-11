package dev.protoflix.tv.ui.screens

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.LoginResponse
import dev.protoflix.core.api.PairingStart
import dev.protoflix.core.api.Unreachable
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.LocalEffects
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontWeight
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** The address a phone opens, the code already in it. */
internal fun pairingLink(server: String, code: String): String = server.trimEnd('/') + "/appareil?code=" + code

/** The page's address as it is read aloud and typed: no « http:// », no trailing slash (a browser adds the first back). */
internal fun readableAddress(server: String): String = server.substringAfter("://").trimEnd('/') + "/appareil"

/*
 * Signing in without typing on the TV. A code and its QR stay on screen until someone signed in
 * elsewhere enters it; the TV asks the server every few seconds with a secret only it holds. An
 * expired code quietly gives way to a new one: this screen can wait as long as the viewer does.
 */
@Composable
fun PairingPane(api: Api, server: String, device: DeviceInfo, onSigned: (LoginResponse) -> Unit, onPassword: () -> Unit) {
    var pairing by remember { mutableStateOf<PairingStart?>(null) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableIntStateOf(0) }

    LaunchedEffect(attempt) {
        pairing = null
        try {
            val p = api.startPairing(device)
            pairing = p
            error = null
            while (true) {
                delay(p.interval_ms.coerceAtLeast(1000))
                val reply = try {
                    api.pollPairing(p.poll_token)
                } catch (_: Unreachable) {
                    null // the server restarts within seconds: keep waiting
                }
                if (reply != null) {
                    onSigned(reply)
                    return@LaunchedEffect
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiError) {
            if (e.code == "not_found") {
                attempt++ // the code has expired: a new one, with no fuss
            } else {
                error = e
                delay(if (e.retryAfter > 0) e.retryAfter * 1000L else 15_000L)
                attempt++
            }
        } catch (e: Exception) {
            error = e
            delay(5000)
            attempt++
        }
    }

    val button = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { button.requestFocus() } }
    val fx = LocalEffects.current
    val p = pairing
    // The server's public address when its admin gave one: a phone on mobile data cannot open the TV's home address.
    val address = p?.public_url?.takeIf { it.isNotBlank() } ?: server
    val home = p != null && p.public_url.isNullOrBlank()
    Row(horizontalArrangement = Arrangement.spacedBy(64.dp), verticalAlignment = Alignment.CenterVertically) {
        // The QR on a white card that comes up once the code is there: nothing to scan is not shown as a grey square.
        val shown by animateFloatAsState(if (p != null) 1f else 0f, tween(fx.dur(Tok.DurEnter), easing = Tok.EaseCine), label = "qr")
        Box(
            Modifier.size(340.dp).clip(Tok.RXl).background(Tok.Surface2).border(1.dp, Tok.Border, Tok.RXl),
            contentAlignment = Alignment.Center,
        ) {
            if (p != null) {
                val qr = remember(p.code, address) { qrImage(pairingLink(address, p.code)) }
                Box(
                    Modifier.fillMaxSize()
                        .graphicsLayer { alpha = shown; scaleX = 0.94f + 0.06f * shown; scaleY = scaleX }
                        .clip(Tok.RXl).background(Color.White).padding(24.dp),
                ) {
                    Image(qr, null, Modifier.fillMaxSize(), contentScale = ContentScale.FillBounds, filterQuality = FilterQuality.None)
                }
            }
        }
        Column(Modifier.width(860.dp)) {
            // What to do, in the order it is done: the camera opens the page, the page asks for the account, one tap.
            Step(1, stringResource(R.string.pair_step_scan))
            Spacer(Modifier.height(14.dp))
            Step(2, stringResource(R.string.pair_step_confirm))
            Spacer(Modifier.height(30.dp))
            Box(Modifier.width(760.dp).height(1.dp).background(Tok.BorderSubtle))
            Spacer(Modifier.height(24.dp))
            // Without a QR reader: the address, short and large enough to copy from the couch, then the code.
            T(stringResource(R.string.pair_no_qr), Type.Small, Tok.TextMuted, maxLines = 1)
            Spacer(Modifier.height(4.dp))
            T(readableAddress(address), Type.H2, Tok.Text, maxLines = 1)
            Spacer(Modifier.height(4.dp))
            T(stringResource(R.string.pair_enter_code), Type.Small, Tok.TextMuted, maxLines = 1)
            Spacer(Modifier.height(14.dp))
            CodeTiles(p?.code)
            Spacer(Modifier.height(20.dp))
            if (p != null && error == null) Waiting(if (home) stringResource(R.string.pair_same_wifi) else null)
            error?.let { T(errorText(it), Type.Label, Tok.Danger) }
            Spacer(Modifier.height(30.dp))
            // The way without a phone, said as a choice and not hidden: a password typed with the remote.
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                T(stringResource(R.string.pair_no_phone), Type.Label, Tok.TextSecondary, maxLines = 1)
                Button(stringResource(R.string.pair_use_password), Modifier.focusRequester(button), onClick = onPassword)
            }
        }
    }
}

/** One step, its number in a ring: read from the couch, in order. */
@Composable
private fun Step(n: Int, text: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp)) {
        Box(Modifier.size(44.dp).clip(Tok.RPill).background(Tok.Surface3).border(1.dp, Tok.BorderStrong, Tok.RPill), contentAlignment = Alignment.Center) {
            T(n.toString(), Type.Label, Tok.Text, maxLines = 1)
        }
        T(text, Type.Body, Tok.TextSecondary, maxLines = 2)
    }
}

/** The code one sign per tile, split in two halves: read across a room and typed on a phone without a slip. */
@Composable
private fun CodeTiles(code: String?) {
    val fx = LocalEffects.current
    // The server writes it in two groups around a hyphen; the hyphen becomes the gap between them, not a tile.
    val signs = code?.filter { it.isLetterOrDigit() }?.toList() ?: List(PlaceholderLength) { null }
    val half = code?.indexOf('-')?.takeIf { it > 0 } ?: ((signs.size + 1) / 2)
    // Waiting for the first code, the empty tiles breathe instead of standing blank.
    val breathe = if (code == null && fx.dissolves) {
        val transition = rememberInfiniteTransition(label = "tiles")
        transition.animateFloat(0.35f, 0.8f, infiniteRepeatable(tween(900), RepeatMode.Reverse), label = "tiles").value
    } else 1f
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        signs.forEachIndexed { i, c ->
            if (i == half) Box(Modifier.padding(horizontal = 10.dp).size(width = 22.dp, height = 4.dp).clip(Tok.RPill).background(Tok.TextMuted))
            Box(
                Modifier
                    .size(width = 76.dp, height = 100.dp)
                    .graphicsLayer { alpha = if (c == null) breathe else 1f }
                    .clip(Tok.RLg)
                    .background(Tok.Surface2)
                    .border(1.dp, if (c == null) Tok.BorderSubtle else Tok.BorderStrong, Tok.RLg),
                contentAlignment = Alignment.Center,
            ) {
                if (c != null) T(c.toString(), Type.Display.copy(fontSize = 58.sp, lineHeight = 64.sp, letterSpacing = 0.sp, fontWeight = FontWeight.Medium), maxLines = 1)
            }
        }
    }
}

private const val PlaceholderLength = 8

/** The TV is listening: a soft pulse and one line, so a still screen never reads as a frozen one. */
@Composable
private fun Waiting(note: String?) {
    val fx = LocalEffects.current
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        val pulse = if (fx.dissolves) {
            val transition = rememberInfiniteTransition(label = "wait")
            transition.animateFloat(0.3f, 1f, infiniteRepeatable(tween(1100), RepeatMode.Reverse), label = "wait").value
        } else 1f
        Box(Modifier.size(10.dp).graphicsLayer { alpha = pulse }.clip(Tok.RPill).background(Tok.Success))
        T(stringResource(R.string.pair_waiting), Type.Small, Tok.TextMuted, maxLines = 1)
        // The home address only answers on the home Wi-Fi: said once, next to the waiting.
        if (note != null) T("· $note", Type.Small, Tok.TextMuted, maxLines = 1)
    }
}

/** Black modules on white, one pixel each: scaled up without smoothing, the edges stay sharp. */
internal fun qrImage(text: String): androidx.compose.ui.graphics.ImageBitmap {
    val hints = mapOf(EncodeHintType.MARGIN to 0, EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M)
    val m = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, hints)
    val bitmap = Bitmap.createBitmap(m.width, m.height, Bitmap.Config.RGB_565)
    for (y in 0 until m.height) for (x in 0 until m.width) {
        bitmap.setPixel(x, y, if (m[x, y]) android.graphics.Color.BLACK else android.graphics.Color.WHITE)
    }
    return bitmap.asImageBitmap()
}
