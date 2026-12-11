package dev.protoflix.mobile.ui

import coil3.Image
import coil3.request.ImageRequest
import coil3.request.allowHardware
import coil3.toBitmap

/** A hardware bitmap cannot be read back. */
actual fun ImageRequest.Builder.readablePixels(): ImageRequest.Builder = allowHardware(false)

actual fun Image.samplePixels(): IntArray? = runCatching {
    val bitmap = toBitmap(24, 24)
    IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
}.getOrNull()
