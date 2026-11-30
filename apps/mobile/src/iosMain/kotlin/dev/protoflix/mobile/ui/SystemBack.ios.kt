package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable

// iOS has no back button; the edge swipe comes with the iOS app (ADR 0033, step 8). Not compiled on Windows.
@Composable
actual fun SystemBack(enabled: Boolean, onBack: () -> Unit) = Unit
