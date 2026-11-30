package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import dev.protoflix.core.playback.MediaPlayer

// AVPlayer's layer and the window's orientation come with the iOS app (ADR 0033, step 8). Not compiled on Windows.

@Composable
actual fun VideoSurface(player: MediaPlayer, modifier: Modifier) = Unit

@Composable
actual fun PlayerWindow(playing: Boolean, aspect: Float?, onPip: (Boolean) -> Unit, onBackground: () -> Unit, onForeground: () -> Unit, landscape: Boolean) = Unit
