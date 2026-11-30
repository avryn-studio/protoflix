package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import dev.protoflix.core.playback.MediaPlayer

/** The picture of [player], drawn by the platform. */
@Composable
expect fun VideoSurface(player: MediaPlayer, modifier: Modifier)

/**
 * The window while a film plays: landscape, without the system bars, the screen kept on. Leaving the app while it
 * plays shrinks it to a picture in picture where the platform has one ([onPip] says when). Going to the background
 * otherwise ([onBackground]) and coming back ([onForeground]) let the playback free and take back its session.
 * [aspect] is the picture's width over its height, for the picture in picture. The screen turns to landscape once
 * [landscape] (under the curtain, so the turn is not seen), with a dissolve rather than a jump.
 */
@Composable
expect fun PlayerWindow(playing: Boolean, aspect: Float?, onPip: (Boolean) -> Unit, onBackground: () -> Unit, onForeground: () -> Unit, landscape: Boolean = true)
