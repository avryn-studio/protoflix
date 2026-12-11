package dev.protoflix.mobile.ui

import coil3.Image
import coil3.request.ImageRequest

actual fun ImageRequest.Builder.readablePixels(): ImageRequest.Builder = this

/** Not read on iOS yet: the scene's colour stands in. */
actual fun Image.samplePixels(): IntArray? = null
