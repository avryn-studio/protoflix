package dev.protoflix.mobile.android

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.database.Cursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import okhttp3.Request
import java.io.File
import java.io.FileNotFoundException
import java.security.MessageDigest

/**
 * The music's covers for Android Auto and the system's controls. They do not load an address of the server: it asks
 * for the session's token, which never leaves the app. They read `content://<app>.covers/c?p=<path>` instead, fetched
 * here with the token and kept in the cache. Not exported: only an app this one granted a cover's address may read it
 * (MusicLibrary grants them to the browser that listed them, the session to its controllers).
 */
class CoverProvider : ContentProvider() {
    override fun onCreate() = true

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        if (mode != "r") throw SecurityException("read only")
        val path = uri.getQueryParameter("p")?.takeIf { safePath(it) } ?: throw FileNotFoundException()
        val app = context?.applicationContext as? MobileApp ?: throw FileNotFoundException()
        val base = app.session.server ?: throw FileNotFoundException()
        val dir = File(app.cacheDir, "covers").apply { mkdirs() }
        val file = File(dir, sha256(base + path))
        if (!file.isFile || System.currentTimeMillis() - file.lastModified() > MAX_AGE_MS) {
            val url = base.trimEnd('/') + path + (if ('?' in path) "&" else "?") + "w=$WIDTH"
            // On a binder thread: the network may be read here. The token goes to the session's own server only (authed).
            app.authed.newCall(Request.Builder().url(url).build()).execute().use { r ->
                val body = r.body
                if (!r.isSuccessful || (r.header("Content-Type")?.startsWith("image/") != true)) throw FileNotFoundException()
                val tmp = File(dir, file.name + ".part")
                tmp.outputStream().use { out -> body.byteStream().copyTo(out) }
                if (!tmp.renameTo(file)) throw FileNotFoundException()
            }
        }
        return ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
    }

    override fun getType(uri: Uri) = "image/*"
    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, selectionArgs: Array<out String>?, sortOrder: String?): Cursor? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?) = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?) = 0

    companion object {
        /** One of the widths the server makes (360, 720, 1440, 2880): the films' artwork refuses any other; sharp in the car. */
        private const val WIDTH = 720
        private const val MAX_AGE_MS = 7L * 24 * 3600 * 1000

        /**
         * A path of the server's own, from its root: not another host ("//host", "@host"), no climbing ("..") and no
         * scheme. What the server gives as a cover's address, as the app's pictures take it (artUrl).
         */
        fun safePath(p: String): Boolean =
            p.startsWith("/") && !p.startsWith("//") && ".." !in p && "\\" !in p && "@" !in p && p.length < 512 && p.none { it.isWhitespace() }

        /** The address a cover is read at, or null for one that is not the server's own (a YouTube image). */
        fun uriFor(context: Context, cover: String?): Uri? {
            if (cover == null || !safePath(cover)) return null
            return Uri.Builder().scheme("content").authority(context.packageName + ".covers").path("c").appendQueryParameter("p", cover).build()
        }

        /** Lets [pkg] read [uri] (Android Auto, the system's controls); this app needs no grant. */
        fun grant(context: Context, pkg: String, uri: Uri?) {
            if (uri == null || pkg == context.packageName) return
            runCatching { context.grantUriPermission(pkg, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
        }

        private fun sha256(s: String) = MessageDigest.getInstance("SHA-256").digest(s.toByteArray()).joinToString("") { "%02x".format(it) }
    }
}
