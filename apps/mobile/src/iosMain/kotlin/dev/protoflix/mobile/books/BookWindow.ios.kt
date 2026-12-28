package dev.protoflix.mobile.books

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import dev.protoflix.core.books.EpubReader

// WKWebView comes with the iOS app (ADR 0033, step 8). Not compiled on Windows.

@Composable
actual fun EpubSurface(reader: EpubReader, paper: Color, modifier: Modifier, missing: @Composable () -> Unit) = missing()

@Composable
actual fun ReadingWindow(bars: Boolean, dark: Boolean, awake: Boolean) = Unit
