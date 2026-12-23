package dev.protoflix.tv.ui.saver

import dev.protoflix.core.screensaver.Scene
import dev.protoflix.core.screensaver.SceneSettings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import java.time.LocalDateTime
import java.util.Locale

class HearthTest {
    private val hour = 3_600_000L

    @Test
    fun `the time stays in the dark beside the hearth, on the screen`() {
        for (minute in 0 until 48 * 60) {
            val p = HearthPlace.at(minute * 60_000L)
            // The opening goes from 15 % to 85 % of the width; the widest line is 11 % wide.
            val fromSide = minOf(p.x, 1 - p.x)
            assertTrue("$minute: ${p.x}", fromSide - 0.055f > 0.015f && fromSide + 0.055f < 0.15f)
            assertTrue("$minute: ${p.y}", p.y in 0.30f..0.75f)
        }
    }

    @Test
    fun `it changes sides each hour, unseen`() {
        assertTrue(HearthPlace.at(hour / 2).x < 0.5f)
        assertTrue(HearthPlace.at(hour + hour / 2).x > 0.5f)
        assertEquals(0f, HearthPlace.at(hour).alpha, 0f)
        assertEquals(0f, HearthPlace.at(hour - 1).alpha, 0f)
        assertEquals(1f, HearthPlace.at(hour + 60_000).alpha, 0f)
    }

    @Test
    fun `it never jumps from one picture to the next`() {
        for (ms in 0 until 2 * hour step 40) {
            val a = HearthPlace.at(ms)
            val b = HearthPlace.at(ms + 40)
            if (a.alpha == 0f && b.alpha == 0f) continue
            assertTrue("$ms", Math.abs(a.x - b.x) < 1e-4 && Math.abs(a.y - b.y) < 1e-3)
        }
    }

    @Test
    fun `the module says when, and a chosen fire starts without it`() {
        val scene = Scene(settings = SceneSettings(idle_min = 12))
        for (kind in SaverKind.entries) {
            assertEquals(12, Saver.idleMinutes(kind, true, scene))
            assertEquals(0, Saver.idleMinutes(kind, true, Scene(settings = SceneSettings(idle_min = 0))))
        }
        assertEquals(0, Saver.idleMinutes(SaverKind.Pictures, false, scene))
        assertEquals(5, Saver.idleMinutes(SaverKind.Fireside, false, null))
        assertEquals(5, Saver.idleMinutes(SaverKind.Christmas, false, null))
    }

    @Test
    fun `a set that keeps up is left alone, a slow one gets fewer points`() {
        fun judged(fps: Int): Boolean { val p = Pace(); return (0..fps * 10).any { p.slow(1 + it * 1_000_000_000L / fps) } }
        assertFalse(judged(60))
        assertFalse(judged(30))
        assertTrue(judged(23))
    }

    @Test
    fun `one slow moment does not lower the picture`() {
        val p = Pace()
        var t = 1L
        var slow = false
        repeat(100) { slow = slow || p.slow(t); t += 33_000_000 }
        t += 2_500_000_000
        repeat(400) { slow = slow || p.slow(t); t += 33_000_000 }
        assertFalse(slow)
    }

    @Test
    fun `the film keeps step with the screen`() {
        assertEquals(1f, filmSpeed(60f), 1e-6f)
        assertEquals(0.999f, filmSpeed(59.94f), 1e-4f)
        assertEquals(1f, filmSpeed(120f), 1e-6f)
        assertEquals(1f, filmSpeed(50f), 1e-6f) // not slowed to 25 pictures a second
    }

    @Test
    fun `uneven pictures are shown evenly, and a jump is followed at once`() {
        val b = Beat()
        val shown = (0 until 60).map { val t = 1_000_000_000L + it * 33_333_333L + if (it % 3 == 0) 6_000_000 else -3_000_000; b.next(t, t)!! }
        assertTrue(shown.zipWithNext { x, y -> y - x }.drop(1).all { it in 32_000_000..34_800_000 })
        val later = 9_000_000_000L
        assertTrue(b.next(later, later)!! - later in 0..50_000_000)
        assertEquals(null, b.next(0, later))
    }

    @Test
    fun `a long title is cut with an ellipsis`() {
        assertEquals("abc", "abc".clipped(3))
        assertEquals("ab…", "abcd".clipped(3))
    }

    @Test
    fun `the day and the temperature`() {
        val now = LocalDateTime.of(2026, 12, 22, 21, 0)
        assertEquals("mar. 22 déc.", hearthLine(now, null, Locale.FRENCH))
        assertTrue(hearthLine(now, 3.6, Locale.ENGLISH).endsWith(" · 4°"))
    }

    /** What the OpenGL code asks for by name exists in the shaders: a renamed uniform would only be ignored on the TV. */
    @Test
    fun `every uniform set is declared, every texture is in the app`() {
        val raw = File("src/main/res/raw")
        val glsl = raw.listFiles { f -> f.name.endsWith(".glsl") }!!.joinToString("\n") { it.readText() }
        val declared = Regex("""uniform [^;]+;""").findAll(glsl).flatMap { Regex("""u[A-Z]\w*""").findAll(it.value) }.map { it.value }.toSet()
        val code = File("src/main/java/dev/protoflix/tv/ui/saver/HearthRenderer.kt").readText()
        val used = Regex(""""(u[A-Z]\w*)"""").findAll(code).map { it.groupValues[1] }.toSet()
        assertEquals(declared, used)
        val hearth = listOf("left", "middle", "right", "embers", "left_high", "middle_high", "right_high", "stone", "shine", "polish")
        for (n in hearth.map { "fire_$it.webp" } + (hearth + "lamps" + "halo").map { "noel_$it.webp" } + "fire_flames.mp4") assertTrue(n, File(raw, n).length() > 1000)
    }
}
