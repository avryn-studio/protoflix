package dev.protoflix.mobile.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.view.View
import android.widget.RemoteViews
import dev.protoflix.core.api.Account
import dev.protoflix.core.api.ResumeEntry
import dev.protoflix.mobile.music.NowPlaying
import dev.protoflix.mobile.ui.Openings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * What the home-screen widgets show, apart from Android so that it is tested: the titles in progress, and who may
 * see them there. A widget stays on screen with the phone locked on some launchers, and anyone holding the phone sees
 * it: nothing for a child's or a teenager's account, nor one behind a quick code (whoever holds the phone is then not
 * sure to be its owner), nothing from the private space (ADR 0018).
 */
internal object WidgetRows {
    const val MAX = 3

    /** A row: [progress] in thousandths, -1 when the length is unknown; [image] a path of the server's own. */
    data class Row(val opening: String, val title: String, val line: String?, val progress: Int, val image: String?)

    fun allowed(a: Account?): Boolean = a != null && (a.role == "adult" || a.role == "admin") && !a.has_quick_code

    fun rows(entries: List<ResumeEntry>, episodeLine: (season: Int, episode: Int, title: String) -> String): List<Row> =
        entries.asSequence().filter { !it.private }.mapNotNull { e ->
            val opening = Openings.play(e.item.id, e.parent_id) ?: return@mapNotNull null
            val episode = e.item.kind == "episode"
            Row(
                opening = opening,
                title = e.parent_title?.takeIf { it.isNotBlank() } ?: e.item.title,
                line = if (episode) episodeLine(e.season_number ?: 0, e.item.index_number ?: 0, e.item.title) else e.item.year?.toString(),
                progress = if (e.duration_ms > 0) (e.position_ms * 1000 / e.duration_ms).toInt().coerceIn(0, 1000) else -1,
                image = (e.item.backdrop ?: e.item.poster)?.url?.takeIf { CoverProvider.safePath(it) },
            )
        }.take(MAX).toList()
}

/** A server picture through [CoverProvider] (fetched with the token, kept a week), made small for a widget. */
private fun picture(context: Context, path: String?, width: Int): Bitmap? {
    val uri = CoverProvider.uriFor(context, path) ?: return null
    return runCatching {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        var sample = 1
        while (bounds.outWidth / (sample * 2) >= width) sample *= 2
        context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample }) }
    }.getOrNull()
}

/** Opens the app, at [opening] when given (Session.opening). */
private fun openApp(context: Context, code: Int, opening: String?): PendingIntent = PendingIntent.getActivity(
    context, code,
    Intent(context, MainActivity::class.java).apply { opening?.let { putExtra(NotificationCheck.EXTRA_OPEN, it) } }
        .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
)

/**
 * « Reprendre » on the home screen: up to three titles in progress, each a touch from the player where it was left.
 * Brought up to date when the app leaves the screen, at the periodic check (NotificationCheck) and at a sign-out; a
 * network failure keeps what was shown.
 */
class ResumeWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, appWidgetIds: IntArray) {
        val pending = goAsync()
        scope.launch {
            try { refresh(context) } finally { pending.finish() }
        }
    }

    companion object {
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        private val one = Mutex()
        private val ROWS = intArrayOf(R.id.resume_row0, R.id.resume_row1, R.id.resume_row2)
        private val IMAGES = intArrayOf(R.id.resume_image0, R.id.resume_image1, R.id.resume_image2)
        private val TITLES = intArrayOf(R.id.resume_title0, R.id.resume_title1, R.id.resume_title2)
        private val LINES = intArrayOf(R.id.resume_line0, R.id.resume_line1, R.id.resume_line2)
        private val BARS = intArrayOf(R.id.resume_bar0, R.id.resume_bar1, R.id.resume_bar2)

        /** Brings the widgets up to date, in the background; [after] lets the player's last position reach the server. */
        fun update(context: Context, after: Long = 0) {
            val app = context.applicationContext
            if (placed(app).isEmpty()) return
            scope.launch {
                delay(after)
                runCatching { refresh(app) }
            }
        }

        private fun placed(context: Context): IntArray =
            AppWidgetManager.getInstance(context).getAppWidgetIds(ComponentName(context, ResumeWidget::class.java))

        suspend fun refresh(context: Context) = one.withLock {
            val ids = placed(context)
            if (ids.isEmpty()) return@withLock
            val app = context.applicationContext as MobileApp
            val api = app.session.api
            val views = if (api == null || app.session.token == null) {
                message(context, R.string.widget_signed_out)
            } else {
                val me = runCatching { api.me() }.getOrElse { return@withLock }
                if (!WidgetRows.allowed(me)) {
                    message(context, R.string.widget_hidden)
                } else {
                    val entries = runCatching { api.resume(limit = 10) }.getOrElse { return@withLock }
                    val rows = WidgetRows.rows(entries) { s, e, t -> context.getString(R.string.widget_episode_line, s, e, t) }
                    if (rows.isEmpty()) message(context, R.string.widget_nothing_resume) else filled(context, rows)
                }
            }
            AppWidgetManager.getInstance(context).updateAppWidget(ids, views)
        }

        private fun base(context: Context) = RemoteViews(context.packageName, R.layout.widget_resume).apply {
            setOnClickPendingIntent(R.id.resume_head, openApp(context, 9100, null))
        }

        private fun message(context: Context, text: Int) = base(context).apply {
            ROWS.forEach { setViewVisibility(it, View.GONE) }
            setViewVisibility(R.id.resume_message, View.VISIBLE)
            setTextViewText(R.id.resume_message, context.getString(text))
            setOnClickPendingIntent(R.id.resume_message, openApp(context, 9101, null))
        }

        private fun filled(context: Context, rows: List<WidgetRows.Row>) = base(context).apply {
            setViewVisibility(R.id.resume_message, View.GONE)
            ROWS.forEachIndexed { i, row ->
                val r = rows.getOrNull(i)
                if (r == null) {
                    setViewVisibility(row, View.GONE)
                    return@forEachIndexed
                }
                setViewVisibility(row, View.VISIBLE)
                setTextViewText(TITLES[i], r.title)
                setTextViewText(LINES[i], r.line.orEmpty())
                setViewVisibility(LINES[i], if (r.line.isNullOrBlank()) View.GONE else View.VISIBLE)
                if (r.progress >= 0) {
                    setViewVisibility(BARS[i], View.VISIBLE)
                    setProgressBar(BARS[i], 1000, r.progress, false)
                } else setViewVisibility(BARS[i], View.GONE)
                val bitmap = picture(context, r.image, 240)
                if (bitmap != null) setImageViewBitmap(IMAGES[i], bitmap) else setImageViewResource(IMAGES[i], R.drawable.widget_tile)
                setOnClickPendingIntent(row, openApp(context, 9110 + i, r.opening))
            }
        }
    }
}

/**
 * The music on the home screen: the song, its album's cover, play or pause, and next. It follows [AndroidMusic],
 * which tells it each change; with nothing playing it opens the app's music.
 */
class MusicWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, appWidgetIds: IntArray) {
        show(context, AndroidMusic.instance?.now?.value)
    }

    companion object {
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        private val one = Mutex()
        /** The last cover drawn, by its path: a pause or a next track on the same album does not read it again. */
        private var cover: Pair<String, Bitmap?>? = null

        fun show(context: Context, now: NowPlaying?) {
            val app = context.applicationContext
            val manager = AppWidgetManager.getInstance(app)
            val ids = manager.getAppWidgetIds(ComponentName(app, MusicWidget::class.java))
            if (ids.isEmpty()) return
            scope.launch {
                one.withLock { runCatching { manager.updateAppWidget(ids, views(app, now)) } }
            }
        }

        private fun views(context: Context, now: NowPlaying?) = RemoteViews(context.packageName, R.layout.widget_music).apply {
            val track = now?.track
            setOnClickPendingIntent(R.id.music_root, openApp(context, 9200, Openings.MUSIC))
            if (now == null || track == null) {
                setTextViewText(R.id.music_title, context.getString(R.string.widget_nothing_playing))
                setViewVisibility(R.id.music_artist, View.GONE)
                setImageViewResource(R.id.music_cover, R.drawable.widget_tile)
                setImageViewResource(R.id.music_toggle, R.drawable.ic_widget_play)
                setContentDescription(R.id.music_toggle, context.getString(R.string.widget_play))
                setOnClickPendingIntent(R.id.music_toggle, openApp(context, 9201, Openings.MUSIC))
                setViewVisibility(R.id.music_next, View.GONE)
                return@apply
            }
            setTextViewText(R.id.music_title, track.title)
            val artist = track.artist.ifBlank { now.album.artist.name }
            setTextViewText(R.id.music_artist, artist)
            setViewVisibility(R.id.music_artist, if (artist.isBlank()) View.GONE else View.VISIBLE)
            val path = track.cover_url ?: now.album.cover_url
            val bitmap = cover?.takeIf { it.first == path }?.second ?: picture(context, path, 240).also { cover = (path ?: "") to it }
            if (bitmap != null) setImageViewBitmap(R.id.music_cover, bitmap) else setImageViewResource(R.id.music_cover, R.drawable.widget_tile)
            setImageViewResource(R.id.music_toggle, if (now.playing) R.drawable.ic_widget_pause else R.drawable.ic_widget_play)
            setContentDescription(R.id.music_toggle, context.getString(if (now.playing) R.string.widget_pause else R.string.widget_play))
            setOnClickPendingIntent(R.id.music_toggle, MusicWidgetButtons.intent(context, MusicWidgetButtons.TOGGLE))
            setViewVisibility(R.id.music_next, View.VISIBLE)
            setOnClickPendingIntent(R.id.music_next, MusicWidgetButtons.intent(context, MusicWidgetButtons.NEXT))
        }
    }
}

/** The music widget's buttons. Not exported: only the widget's own touches, which Android sends for the app, reach it. */
class MusicWidgetButtons : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val music = AndroidMusic.instance
        if (music?.now?.value == null) {
            // The app was closed since: nothing to drive, the widget says so.
            MusicWidget.show(context, null)
            return
        }
        when (intent.action) {
            TOGGLE -> music.toggle()
            NEXT -> music.next()
        }
    }

    companion object {
        const val TOGGLE = "dev.protoflix.mobile.widget.TOGGLE"
        const val NEXT = "dev.protoflix.mobile.widget.NEXT"

        fun intent(context: Context, action: String): PendingIntent = PendingIntent.getBroadcast(
            context, action.hashCode(),
            Intent(context, MusicWidgetButtons::class.java).setAction(action),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }
}
