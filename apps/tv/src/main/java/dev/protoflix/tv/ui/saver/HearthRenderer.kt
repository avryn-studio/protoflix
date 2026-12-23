package dev.protoflix.tv.ui.saver

import android.annotation.SuppressLint
import android.app.ActivityManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.SurfaceTexture
import android.opengl.EGL14
import android.opengl.EGLExt
import android.opengl.GLES11Ext
import android.opengl.GLES30.*
import android.opengl.GLSurfaceView
import android.opengl.GLUtils
import android.view.Surface
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import dev.protoflix.tv.BuildConfig
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import java.nio.ByteBuffer
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import javax.microedition.khronos.egl.EGLConfig
import javax.microedition.khronos.opengles.GL10
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.random.Random

/*
 * The fireside, drawn (ADR 0043). Three things make it:
 *  - the hearth, path traced once on a computer (apps/tools/hearth): the colour of its surfaces, and the light each
 *    receives from six places of the flames, at their foot and at their height, and from the embers;
 *  - the flames, burning gas simulated in three dimensions round those same logs, and filmed: the TV's video decoder
 *    plays them, which even a slow set does without effort;
 *  - this renderer, which lights the first with the second picture after picture, so that the shadows move with the
 *    flames, and adds what never repeats: the embers' breath, the sparks, the halo.
 */

/** The hearths to choose from. The fire is the same; at Christmas a garland, small lamps, glass balls and two parcels are there. */
internal enum class Hearth(val still: Int, val low: IntArray, val high: IntArray, val stone: IntArray, val polish: IntArray, val lamps: Float) {
    Plain(
        R.drawable.fireside, intArrayOf(R.raw.fire_left, R.raw.fire_middle, R.raw.fire_right, R.raw.fire_embers),
        intArrayOf(R.raw.fire_left_high, R.raw.fire_middle_high, R.raw.fire_right_high), intArrayOf(R.raw.fire_stone, R.raw.fire_shine), intArrayOf(R.raw.fire_polish), 0f,
    ),
    Christmas(
        R.drawable.fireside_noel, intArrayOf(R.raw.noel_left, R.raw.noel_middle, R.raw.noel_right, R.raw.noel_embers),
        intArrayOf(R.raw.noel_left_high, R.raw.noel_middle_high, R.raw.noel_right_high, R.raw.noel_lamps), intArrayOf(R.raw.noel_stone, R.raw.noel_shine),
        intArrayOf(R.raw.noel_polish, R.raw.noel_halo), 0.3f,
    ),
}

/** Whether the TV can draw it; else the fire is a still picture. */
fun hearthDrawable(context: Context): Boolean =
    (context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager).deviceConfigurationInfo.reqGlEsVersion >= 0x30000

@SuppressLint("ViewConstructor")
@OptIn(UnstableApi::class)
internal class HearthView(context: Context, hearth: Hearth, sharp: Boolean, private val failed: () -> Unit) : GLSurfaceView(context) {
    private val renderer: HearthRenderer = HearthRenderer(context.applicationContext, hearth, sharp, ::requestRender, ::filmTo, { post { fail() } }, { h -> post { smaller(h) } })
    private val size = "${hearth.name}_${BuildConfig.VERSION_CODE}" // another version may draw quicker: judged again
    private var player: ExoPlayer? = null
    private var gone = false

    init {
        setEGLContextClientVersion(3)
        setEGLConfigChooser(8, 8, 8, 0, 0, 0)
        setRenderer(renderer)
        renderMode = RENDERMODE_WHEN_DIRTY // a picture of the film, a picture of the hearth
        // What this set held the last time: it does not stumble at each opening to find it again.
        val h = if (sharp) context.app.store.hearthHeight(size).coerceAtMost(resources.displayMetrics.heightPixels) else 720
        holder.setFixedSize(h * 16 / 9, h)
    }

    private fun smaller(h: Int) { holder.setFixedSize(h * 16 / 9, h); context.app.store.setHearthHeight(size, h) }

    fun words(caption: Bitmap?, music: Bitmap?) { renderer.caption.set(caption); renderer.music.set(music); renderer.newWords = true }

    fun night(on: Boolean) { renderer.dim = if (on) 0.5f else 1f }

    private fun fail() { if (!gone) { gone = true; failed() } }

    /** The renderer is ready to receive the film. */
    private fun filmTo(surface: Surface) { post {
        if (gone) return@post
        player?.release()
        player = ExoPlayer.Builder(context).build().apply {
            setVideoSurface(surface)
            repeatMode = Player.REPEAT_MODE_ONE
            setMediaItem(MediaItem.fromUri("android.resource://${context.packageName}/${R.raw.fire_flames}"), Random.nextLong(FILM_MS))
            addListener(object : Player.Listener { override fun onPlayerError(error: PlaybackException) = fail() })
            setPlaybackSpeed(filmSpeed(display?.refreshRate ?: 60f))
            prepare()
            play()
        }
        // A film that never starts leaves no black screen.
        postDelayed({ if (!renderer.lit) fail() }, 8_000)
    } }

    override fun onDetachedFromWindow() {
        gone = true
        player?.release()
        player = null
        super.onDetachedFromWindow() // ends the drawing thread
        renderer.release()
    }

    /** Behind another app, or the screen off: nothing decodes. */
    override fun onWindowVisibilityChanged(visibility: Int) {
        super.onWindowVisibilityChanged(visibility)
        player?.playWhenReady = visibility == VISIBLE
    }

    private companion object { const val FILM_MS = 35_000L }
}

private class HearthRenderer(
    private val context: Context,
    private val hearth: Hearth,
    private val sharp: Boolean,
    private val redraw: () -> Unit,
    private val filmTo: (Surface) -> Unit,
    private val failed: () -> Unit,
    private val resize: (Int) -> Unit,
) : GLSurfaceView.Renderer {
    val caption = AtomicReference<Bitmap?>()
    val music = AtomicReference<Bitmap?>()
    @Volatile var newWords = false
    @Volatile var dim = 1f
    /** The first flames were drawn. */
    @Volatile var lit = false
        private set

    private class Target(val texture: Int, val frame: Int, val w: Int, val h: Int)
    private class Words(val texture: Int, val w: Float, val h: Float)

    private var film = 0
    @Volatile private var stream: SurfaceTexture? = null
    private val waiting = AtomicInteger() // pictures of the film decoded and not drawn yet
    private val beat = Beat()
    private var programs = emptyMap<String, Int>()
    private lateinit var glow: Array<Target>
    private var light = 0
    private var high = 0
    private var stone = 0
    private var polish = 0
    private var words = listOf<Words?>(null, null)
    private var width = 1
    private var height = 1
    private var broken = false
    private val turn = FloatArray(16)
    private val began = System.nanoTime()
    private val offset = Random.nextFloat() * 900f
    private var firstPicture = 0L
    private var shade = 0f
    private var shown: Bitmap? = null // the music's line on screen, and how far it has come up
    private var rise = 0f
    private val pace = Pace()

    override fun onSurfaceCreated(gl: GL10?, config: EGLConfig?) {
        try {
            build()
        } catch (e: Exception) {
            android.util.Log.w("Hearth", "not drawable here", e)
            broken = true
            failed()
        }
    }

    private fun build() {
        programs = mapOf(
            "first" to program(R.raw.fire_full_vert, R.raw.fire_glow_frag, "uFrom"), "glow" to program(R.raw.fire_full_vert, R.raw.fire_glow_frag),
            "room" to program(R.raw.fire_room_vert, R.raw.fire_room_frag, "uFlame"), "spark" to program(R.raw.fire_spark_vert, R.raw.fire_spark_frag),
            "text" to program(R.raw.fire_text_vert, R.raw.fire_text_frag),
        )
        glDisable(GL_DEPTH_TEST)
        val v = IntArray(1).also { glGenVertexArrays(1, it, 0) }
        glBindVertexArray(v[0])
        glow = Array(2) { target(96, 64, GL_RGB10_A2) }
        // A quarter of the points on a set told to spare its memory.
        val half = if (sharp) 1 else 2
        light = joined(half, hearth.low)
        high = joined(half, hearth.high)
        stone = joined(half, hearth.stone, colour = true)
        polish = joined(if (hearth.lamps > 0) half else half * 2, hearth.polish)
        film = texture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES)
        stream?.release()
        val s = SurfaceTexture(film)
        waiting.set(0)
        s.setOnFrameAvailableListener { waiting.incrementAndGet(); redraw() }
        stream = s
        words = listOf(null, null)
        newWords = true
        val e = glGetError()
        check(e == GL_NO_ERROR) { "OpenGL error $e" }
        filmTo(Surface(s))
    }

    override fun onSurfaceChanged(gl: GL10?, w: Int, h: Int) { width = w; height = h }

    override fun onDrawFrame(gl: GL10?) {
        val s = stream
        if (broken || s == null) return
        // One picture of the film each time, in order: two can come at once. Only a set far behind skips some.
        val fresh = waiting.get() > 0
        if (fresh) do s.updateTexImage() while (waiting.decrementAndGet() > 2)
        s.getTransformMatrix(turn)
        val now = System.nanoTime()
        if (s.timestamp == 0L && !lit) { glClearColor(0f, 0f, 0f, 1f); glClear(GL_COLOR_BUFFER_BIT); return }
        if (firstPicture == 0L) firstPicture = now
        // Too slow at full size: the same picture with fewer points, stretched by the screen's own scaler.
        if (height > 720 && pace.slow(now)) resize(if (height > 900) 900 else 720)
        // Lit from the dark in two seconds; the night comes as softly.
        val aim = dim * ((now - firstPicture) / 2e9f).coerceIn(0f, 1f)
        shade += (aim - shade).coerceIn(-0.02f, 0.02f)
        val t = ((now - began) / 1_000_000 % 21_600_000) / 1000f + offset

        blur(film, 1f / 96, 0f, true, 0)
        blur(glow[0].texture, 0f, 1f / 64, false, 1)
        blur(glow[1].texture, 2.2f / 96, 0f, false, 0)
        blur(glow[0].texture, 0f, 2.2f / 64, false, 1)

        use("room", null)
        bind("uGlow", glow[1].texture, 0); bind("uLight", light, 1); bind("uStone", stone, 2); bind("uPolish", polish, 3); bind("uFlame", film, 4, GLES11Ext.GL_TEXTURE_EXTERNAL_OES); bind("uHigh", high, 5)
        turned(true)
        glUniform1f(at("uLamps"), hearth.lamps)
        view(t)
        glUniform1f(at("uEmbers"), 0.93f + 0.07f * sin(t * 0.37f) * sin(t * 0.23f)); glUniform1f(at("uTime"), t); glUniform1f(at("uDim"), shade)
        glDrawArrays(GL_TRIANGLES, 0, 3)

        glEnable(GL_BLEND); glBlendFunc(GL_ONE, GL_ONE)
        use("spark", null)
        view(t)
        glUniform1f(at("uTime"), t); glUniform1f(at("uAspect"), 16f / 9f); glUniform1f(at("uDim"), shade)
        glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, SPARKS)
        write()
        glDisable(GL_BLEND)
        lit = true
        // Shown at its own moment, not as soon as drawn: the decoder gives its pictures by fits and starts.
        if (fresh) beat.next(s.timestamp, System.nanoTime())?.let { EGLExt.eglPresentationTimeANDROID(EGL14.eglGetCurrentDisplay(), EGL14.eglGetCurrentSurface(EGL14.EGL_DRAW), it) }
        if (waiting.get() > 0) redraw()
    }

    fun release() { stream?.release(); stream = null }

    private fun write() {
        if (newWords) {
            newWords = false
            words.forEach { if (it != null) glDeleteTextures(1, intArrayOf(it.texture), 0) }
            val line = music.get()
            if (line !== shown) { shown = line; rise = 0f } // a new song comes up softly
            words = listOf(caption.get(), line).map { b ->
                b?.let {
                    val x = texture(GL_TEXTURE_2D)
                    GLUtils.texImage2D(GL_TEXTURE_2D, 0, it, 0)
                    // Drawn for a screen 1920 wide.
                    Words(x, it.width / 1920f, it.height / 1080f)
                }
            }
        }
        rise = (rise + 0.015f).coerceAtMost(1f)
        val place = HearthPlace.at(System.currentTimeMillis() + java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()))
        words.forEachIndexed { i, w ->
            if (w == null) return@forEachIndexed
            use("text", null)
            bind("uGlow", glow[1].texture, 0); bind("uText", w.texture, 1)
            if (i == 0) glUniform4f(at("uBox"), place.x, 1f - place.y, w.w, w.h) else glUniform4f(at("uBox"), 0.5f + place.sway, 1f - HearthPlace.MUSIC_Y, w.w, w.h)
            // At night the words darken half as much as the fire: too dark to read from a sofa otherwise (seen 2026-12-22).
            glUniform1f(at("uDim"), shade * (2f - shade) * (if (i == 0) place.alpha * 0.62f else rise * 0.54f))
            glDrawArrays(GL_TRIANGLE_STRIP, 0, 4)
        }
    }

    /** The picture drifts by a hundredth of the screen over minutes: no bright edge stays on the same points. */
    private fun view(t: Float) {
        glUniform4f(at("uView"), 0.012f + 0.011f * sin(t / 97f), 0.012f + 0.011f * cos(t / 131f), 0.976f, 0.976f)
        glUniform4f(at("uFrame"), FRAME[0], FRAME[1], FRAME[2], FRAME[3])
    }

    private fun blur(from: Int, dx: Float, dy: Float, first: Boolean, to: Int) {
        use(if (first) "first" else "glow", glow[to])
        bind("uFrom", from, 0, if (first) GLES11Ext.GL_TEXTURE_EXTERNAL_OES else GL_TEXTURE_2D); turned(first); glUniform2f(at("uStride"), dx, dy); glUniform1i(at("uFirst"), if (first) 1 else 0)
        glDrawArrays(GL_TRIANGLES, 0, 3)
    }

    /** The decoder's picture may be a part of its buffer, upside down: a matrix says so, without ever a rotation here. */
    private fun turned(film: Boolean) = if (film) glUniform4f(at("uTurn"), turn[12], turn[13], turn[0], turn[5]) else glUniform4f(at("uTurn"), 0f, 0f, 1f, 1f)

    /* OpenGL, in few words */

    private var current = 0
    private val places = HashMap<Pair<Int, String>, Int>()

    private fun use(name: String, to: Target?) {
        current = programs.getValue(name)
        glUseProgram(current)
        glBindFramebuffer(GL_FRAMEBUFFER, to?.frame ?: 0)
        glViewport(0, 0, to?.w ?: width, to?.h ?: height)
    }

    private fun at(name: String) = places.getOrPut(current to name) { glGetUniformLocation(current, name) }

    private fun bind(name: String, texture: Int, unit: Int, kind: Int = GL_TEXTURE_2D) {
        glActiveTexture(GL_TEXTURE0 + unit); glBindTexture(kind, texture); glUniform1i(at(name), unit)
    }

    /** [film]: the texture of the shader that is the decoder's own picture, read without a copy. */
    private fun program(vertex: Int, fragment: Int, film: String? = null): Int {
        val p = glCreateProgram()
        for ((kind, source) in listOf(GL_VERTEX_SHADER to vertex, GL_FRAGMENT_SHADER to fragment)) {
            val s = glCreateShader(kind)
            val text = context.resources.openRawResource(source).bufferedReader().use { it.readText() }
            glShaderSource(s, if (film == null || kind == GL_VERTEX_SHADER) text else text.replaceFirst("\n", "\n#extension GL_OES_EGL_image_external_essl3 : require\n").replace("sampler2D $film;", "samplerExternalOES $film;"))
            glCompileShader(s)
            val ok = IntArray(1).also { glGetShaderiv(s, GL_COMPILE_STATUS, it, 0) }
            check(ok[0] != 0) { context.resources.getResourceEntryName(source) + ": " + glGetShaderInfoLog(s) }
            glAttachShader(p, s)
            glDeleteShader(s)
        }
        glLinkProgram(p)
        val ok = IntArray(1).also { glGetProgramiv(p, GL_LINK_STATUS, it, 0) }
        check(ok[0] != 0) { context.resources.getResourceEntryName(fragment) + ": " + glGetProgramInfoLog(p) }
        places.keys.removeAll { it.first == p } // a number given again after the context was lost
        return p
    }

    private fun texture(kind: Int): Int {
        val t = IntArray(1).also { glGenTextures(1, it, 0) }[0]
        glActiveTexture(GL_TEXTURE0)
        glBindTexture(kind, t)
        glTexParameteri(kind, GL_TEXTURE_MIN_FILTER, GL_LINEAR); glTexParameteri(kind, GL_TEXTURE_MAG_FILTER, GL_LINEAR)
        glTexParameteri(kind, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE); glTexParameteri(kind, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE)
        return t
    }

    private fun target(w: Int, h: Int, format: Int): Target {
        val t = texture(GL_TEXTURE_2D)
        glTexStorage2D(GL_TEXTURE_2D, 1, format, w, h)
        val f = IntArray(1).also { glGenFramebuffers(1, it, 0) }[0]
        glBindFramebuffer(GL_FRAMEBUFFER, f)
        glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, t, 0)
        check(glCheckFramebufferStatus(GL_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE) { "no target $format" }
        return Target(t, f, w, h)
    }

    /**
     * Grey pictures joined as the channels of one texture; a first picture in colour, followed by a grey one for the
     * fourth channel. Rows from the bottom, as OpenGL counts them.
     */
    private fun joined(smaller: Int, pictures: IntArray, colour: Boolean = false): Int {
        val o = BitmapFactory.Options().apply { inScaled = false; inSampleSize = smaller }
        var out: ByteArray? = null
        var w = 0
        var h = 0
        pictures.forEachIndexed { n, id ->
            val b = context.resources.openRawResource(id).use { BitmapFactory.decodeStream(it, null, o) } ?: error("picture $n")
            if (out == null) { w = b.width; h = b.height; out = ByteArray(w * h * 4) }
            val row = IntArray(w)
            val to = out!!
            for (y in 0 until h) {
                b.getPixels(row, 0, w, 0, y, w, 1)
                var i = (h - 1 - y) * w * 4
                if (colour && n == 0) for (c in row) { to[i] = (c shr 16).toByte(); to[i + 1] = (c shr 8).toByte(); to[i + 2] = c.toByte(); i += 4 }
                else { i += if (colour) 3 else n; for (c in row) { to[i] = (c shr 16).toByte(); i += 4 } }
            }
            b.recycle()
        }
        val t = texture(GL_TEXTURE_2D)
        val data = ByteBuffer.allocateDirect(w * h * 4).put(out!!).apply { flip() }
        glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, data)
        return t
    }

    private companion object {
        const val SPARKS = 28
        /** Where the film stands in the picture: the camera of apps/tools/hearth, which prints it. */
        val FRAME = floatArrayOf(0.22170f, 0.21045f, 0.55661f, 0.76464f)
    }
}

/** Whether drawing keeps up with the film (30 pictures a second), judged over two seconds, twice in a row. */
internal class Pace {
    private var start = 0L
    private var pictures = 0
    private var late = 0

    fun slow(nanos: Long): Boolean {
        if (start == 0L) { start = nanos; return false }
        pictures++
        val span = nanos - start
        if (span < 2_000_000_000L) return false
        late = if (pictures * 1e9 / span < 28) late + 1 else 0
        start = nanos
        pictures = 0
        return late >= 2
    }
}

/**
 * How fast to play the film so that each picture stays the same number of the screen's refreshes: a TV at 59.94 Hz would
 * else show one for one or three of them now and then. At another rate (50 Hz), the film keeps its own speed.
 */
internal fun filmSpeed(refresh: Float): Float {
    val each = (refresh / FILM_RATE).roundToInt().coerceAtLeast(1)
    val speed = refresh / each / FILM_RATE
    return if (abs(speed - 1f) < 0.01f) speed else 1f
}

private const val FILM_RATE = 30f

/** When to show each picture of the film: evenly, a little after its time, so that a late one is still ready. */
internal class Beat {
    private var last = 0L

    /** [stamp]: when the player wanted it shown. Null when that is no time of this clock. */
    fun next(stamp: Long, now: Long): Long? {
        if (abs(stamp - now) > 500_000_000L) { last = 0L; return null }
        val due = last + STEP
        // Follows the player slowly; a pause or the film starting over sets it right at once.
        last = if (last == 0L || abs(stamp - due) > STEP / 2) stamp else due + (stamp - due) / 16
        return last + LATE
    }

    private companion object {
        const val STEP = 33_333_333L
        const val LATE = 33_400_000L
    }
}
