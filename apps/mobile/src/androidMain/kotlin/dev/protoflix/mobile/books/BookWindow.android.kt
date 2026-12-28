package dev.protoflix.mobile.books

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import dev.protoflix.core.books.EpubPage
import dev.protoflix.core.books.EpubReader
import dev.protoflix.core.books.PdfPages

@Composable
actual fun EpubSurface(reader: EpubReader, paper: Color, modifier: Modifier, missing: @Composable () -> Unit) {
    val context = LocalContext.current
    // The system may take the page's process: another page takes its place, where one was.
    var life by remember(reader) { mutableIntStateOf(0) }
    key(reader, life) {
        val page = remember { EpubPage.open(context, reader, touch = true) { life++ } }
        // No early return here: out of an inlined composable, it makes a class Android cannot take.
        if (page == null) {
            missing()
        } else {
            DisposableEffect(Unit) { onDispose { page.close() } }
            AndroidView(factory = { page }, modifier = modifier, update = { it.setBackgroundColor(paper.toArgb()) })
        }
    }
}

@Composable
actual fun ReadingWindow(bars: Boolean, dark: Boolean, awake: Boolean) {
    val activity = LocalContext.current.activity() ?: return
    val system = remember(activity) { WindowCompat.getInsetsController(activity.window, activity.window.decorView) }
    var before by remember { mutableStateOf<Pair<Boolean, Boolean>?>(null) }
    DisposableEffect(system) {
        before = system.isAppearanceLightStatusBars to system.isAppearanceLightNavigationBars
        system.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        onDispose {
            system.show(WindowInsetsCompat.Type.systemBars())
            before?.let { (status, navigation) ->
                system.isAppearanceLightStatusBars = status
                system.isAppearanceLightNavigationBars = navigation
            }
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
    }
    LaunchedEffect(bars) { if (bars) system.show(WindowInsetsCompat.Type.systemBars()) else system.hide(WindowInsetsCompat.Type.systemBars()) }
    LaunchedEffect(dark, before) {
        if (before == null) return@LaunchedEffect
        system.isAppearanceLightStatusBars = !dark
        system.isAppearanceLightNavigationBars = !dark
    }
    LaunchedEffect(awake) {
        if (awake) activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) else activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
    }
}

/** Android's own PDF drawing, in its isolated process. */
fun androidPdf(context: Context, path: String): PdfFile = object : PdfFile {
    private val pages = PdfPages(context.applicationContext, path)
    override suspend fun open(): Int = when (val o = pages.open()) {
        is PdfPages.Opened.Pages -> o.count
        PdfPages.Opened.Locked -> -1
        PdfPages.Opened.Broken -> 0
    }
    override suspend fun draw(page: Int, width: Int, height: Int) = pages.draw(page, width, height)?.asImageBitmap()
    override fun close() = pages.close()
}

private tailrec fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}
