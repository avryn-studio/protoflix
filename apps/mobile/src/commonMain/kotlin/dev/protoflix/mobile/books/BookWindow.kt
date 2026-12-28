package dev.protoflix.mobile.books

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import dev.protoflix.core.books.EpubReader

/** The closed page an EPUB is shown in, on [paper]; [missing] where the device has none to show it with. */
@Composable
expect fun EpubSurface(reader: EpubReader, paper: Color, modifier: Modifier, missing: @Composable () -> Unit)

/**
 * The window while a book is open: the system's bars hidden with the reader's own ([bars]), drawn for a [dark] paper;
 * the screen stays lit while one reads ([awake]).
 */
@Composable
expect fun ReadingWindow(bars: Boolean, dark: Boolean, awake: Boolean)

/** A PDF of the device, drawn away from the app (core's PdfPages on Android). */
interface PdfFile {
    /** Its pages; 0 when it cannot be drawn, -1 behind a password. */
    suspend fun open(): Int
    /** A page (from 0) as large as fits; null when it cannot be drawn. */
    suspend fun draw(page: Int, width: Int, height: Int): ImageBitmap?
    fun close()
}
