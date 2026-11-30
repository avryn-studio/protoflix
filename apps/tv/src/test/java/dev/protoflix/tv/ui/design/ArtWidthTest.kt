package dev.protoflix.tv.ui.design

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ArtWidthTest {
    /** catalog.ParseWidth answers 400 to anything else, and then no image shows at all. */
    @Test
    fun everyWidthIsOneTheServerAccepts() {
        for (w in listOf(ArtWidth.Small, ArtWidth.Medium, ArtWidth.Large, ArtWidth.Logo)) {
            assertTrue("width $w", w in setOf(0, 360, 720, 1440, 2880))
        }
    }

    @Test
    fun noWidthAsksForTheDefaultSize() {
        assertEquals("http://s/api/v1/artwork/a", artUrl("http://s/", "/api/v1/artwork/a", ArtWidth.Large))
        assertEquals("http://s/api/v1/artwork/a?w=360", artUrl("http://s/", "/api/v1/artwork/a", ArtWidth.Small))
        assertEquals("http://s/x?t=1&w=720", artUrl("http://s", "/x?t=1", ArtWidth.Medium))
    }
}
