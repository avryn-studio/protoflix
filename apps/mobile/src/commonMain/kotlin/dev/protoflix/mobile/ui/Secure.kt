package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable

/**
 * While a screen calling this is shown, the system keeps it out of the recent apps' thumbnails and out of what other
 * apps capture of the screen (audit V1, zone 7): sign-in, codes, the private space and its photos.
 */
@Composable
expect fun SecureScreen()
