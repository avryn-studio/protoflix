package dev.protoflix.mobile.ui

import coil3.Image
import coil3.toBitmap

actual fun Image.samplePixels(): IntArray? = runCatching {
    val bitmap = toBitmap(24, 24)
    IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
}.getOrNull()
