package dev.protoflix.core.books

import android.annotation.SuppressLint
import android.content.Context
import android.net.Uri
import android.view.ActionMode
import android.view.Menu
import android.view.MenuItem
import android.view.View
import android.view.ViewGroup
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebMessage
import android.webkit.WebMessagePort
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import java.security.MessageDigest

/**
 * The closed page an EPUB is shown in, on Android: the site's own (server/internal/books/frame), carried by the app and
 * given the same policy. It loads nothing, from the network nor from the device: every address but its own is refused. The
 * two sides speak through one message port; nothing of the app is reachable from the page.
 */
@SuppressLint("ViewConstructor")
class EpubPage private constructor(context: Context, private val reader: EpubReader, touch: Boolean, private val onGone: () -> Unit) : WebView(context) {
    private var port: WebMessagePort? = null

    init {
        settings.apply {
            // The page's one script, known by its hash; a book's own never runs (the page's policy).
            @SuppressLint("SetJavaScriptEnabled")
            javaScriptEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            domStorageEnabled = false
            cacheMode = WebSettings.LOAD_NO_CACHE
            setGeolocationEnabled(false)
            setSupportZoom(false)
            setSupportMultipleWindows(false)
            // The size of the letters is the reader's to choose.
            textZoom = 100
        }
        // Sized by the app: left to « as tall as its content », Android makes every height in percent zero, and the page blank.
        layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        overScrollMode = View.OVER_SCROLL_NEVER
        isVerticalScrollBarEnabled = false
        isHorizontalScrollBarEnabled = false
        // Driven by a remote, the keys are the app's: the page never takes the focus.
        isFocusable = touch
        isFocusableInTouchMode = touch
        webViewClient = Closed()
        loadUrl(ADDRESS)
    }

    fun close() {
        reader.disconnected()
        port?.close()
        port = null
        stopLoading()
        destroy()
    }

    // Words chosen: the app has its own bar for them, the system's would sit on top of it.
    override fun startActionMode(callback: ActionMode.Callback, type: Int): ActionMode? = super.startActionMode(Quiet(callback), type)

    private class Quiet(private val real: ActionMode.Callback) : ActionMode.Callback2() {
        override fun onCreateActionMode(mode: ActionMode, menu: Menu) = real.onCreateActionMode(mode, menu).also { menu.clear() }
        override fun onPrepareActionMode(mode: ActionMode, menu: Menu): Boolean {
            real.onPrepareActionMode(mode, menu)
            menu.clear()
            return true
        }
        override fun onActionItemClicked(mode: ActionMode, item: MenuItem) = false
        override fun onDestroyActionMode(mode: ActionMode) = real.onDestroyActionMode(mode)
    }

    private inner class Closed : WebViewClient() {
        override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse =
            if (request.isForMainFrame && request.url.toString() == ADDRESS) {
                WebResourceResponse("text/html", "utf-8", 200, "OK", HEADERS, HTML.byteInputStream())
            } else {
                WebResourceResponse("text/plain", "utf-8", 403, "Refused", emptyMap(), ByteArray(0).inputStream())
            }

        // Nothing leads out of the page.
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true

        override fun onPageFinished(view: WebView, url: String) {
            if (port != null || url != ADDRESS) return
            settings.blockNetworkLoads = true
            val (ours, theirs) = createWebMessageChannel()
            port = ours
            ours.setWebMessageCallback(object : WebMessagePort.WebMessageCallback() {
                override fun onMessage(port: WebMessagePort, message: WebMessage) { message.data?.let(reader::hear) }
            })
            reader.connected { text -> runCatching { ours.postMessage(WebMessage(text)) } }
            // Its origin is its own, without a name: only « * » says it, and the page is known to be ours.
            postWebMessage(WebMessage("pf-port", arrayOf(theirs)), Uri.parse("*"))
        }

        // The system took its process (memory, a crash): the app goes on, with a new page.
        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            port = null
            reader.disconnected()
            onGone()
            return true
        }
    }

    companion object {
        private const val ADDRESS = "https://book.protoflix.invalid/"

        /** Null where Android has no page to show it in: its WebView is missing, or being updated. */
        fun open(context: Context, reader: EpubReader, touch: Boolean, onGone: () -> Unit): EpubPage? = try {
            EpubPage(context, reader, touch, onGone)
        } catch (_: Exception) {
            null
        }

        private val HTML by lazy {
            "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>ProtoFlix</title><style>" +
                FrameSource.CSS + "</style></head><body>" + FrameSource.BODY + "<script>" + FrameSource.JS + "</script></body></html>"
        }
        private val HEADERS by lazy {
            val hash = android.util.Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(FrameSource.JS.toByteArray()), android.util.Base64.NO_WRAP)
            mapOf(
                "Content-Security-Policy" to "sandbox allow-scripts; default-src 'none'; script-src 'sha256-$hash'; style-src 'unsafe-inline'; " +
                    "img-src blob:; font-src blob:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
                "X-Content-Type-Options" to "nosniff",
                "Referrer-Policy" to "no-referrer",
                "Cache-Control" to "no-store",
            )
        }
    }
}
