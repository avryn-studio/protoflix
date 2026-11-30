package dev.protoflix.core.surfaces

import dev.protoflix.core.api.Wire
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * The TV reads the contract's own examples (api/surfaces/examples, ADR 0030), the same files the server and the web
 * test against: if the contract moves, this test says so.
 */
class SurfacesTest {
    private fun example(name: String) = Wire.parseToJsonElement(File(EXAMPLES, name).readText()).jsonObject

    @Test
    fun `the list keeps the placements this version knows`() {
        val list = Wire.decodeFromJsonElement(SurfaceList.serializer(), example("list.json"))
        assertTrue(list.surfaces.isNotEmpty())
        val known = list.surfaces.filter { it.placement in Placement.known }
        assertTrue("an unknown placement is in the example", known.size < list.surfaces.size)
        assertTrue(known.any { it.placement == Placement.NAV })
    }

    @Test
    fun `the downloads page reads, an unknown block is skipped, an essential one says to update`() {
        val doc = Blocks.doc(example("downloads-queue.json"))
        assertTrue(doc.refreshS >= 5)
        val kinds = doc.blocks.map { it::class.simpleName }
        assertTrue(kinds.toString(), doc.blocks.any { it is Block.Stats })
        assertTrue(kinds.toString(), doc.blocks.any { it is Block.Section })
        assertEquals("one update line, whatever the number of essential blocks", 1, doc.blocks.count { it == Block.UpdateNeeded })
        val rows = doc.blocks.filterIsInstance<Block.Section>().flatMap { it.blocks }.filterIsInstance<Block.Rows>().flatMap { it.items }
        assertTrue(rows.isNotEmpty())
        assertTrue(rows.any { it.progress != null })
        assertTrue(rows.any { it.action?.type == "open_item" })
    }

    @Test
    fun `a form keeps its typed fields and its submit`() {
        val doc = Blocks.doc(example("form.json"))
        val form = doc.blocks.filterIsInstance<Block.Form>().single()
        assertEquals(setOf("text", "choice", "int", "bool"), form.fields.map { it.type }.toSet())
        assertNotNull(form.submit?.action)
        assertTrue(doc.blocks.any { it is Block.Cards } && doc.blocks.any { it is Block.Empty } && doc.blocks.any { it is Block.Notice })
    }

    @Test
    fun `title and player blocks read, with their actions`() {
        val doc = Blocks.doc(example("title-and-player.json"))
        val flat = doc.blocks.flatMap { if (it is Block.Section) it.blocks else listOf(it) }
        val shapes = flat.filterIsInstance<Block.Cards>().map { it.shape }.toSet()
        assertTrue(shapes.toString(), "wide" in shapes && "square" in shapes)
        val buttons = flat.filterIsInstance<Block.Actions>().flatMap { it.items }
        assertTrue(buttons.any { it.action?.confirm != null && it.action.destructive })
    }

    @Test
    fun `every action result of the contract is understood`() {
        val results = example("action-results.json")["results"]!!.jsonArray.map { Blocks.result(it.jsonObject) }
        assertTrue(results.all { it != null })
        assertEquals(
            listOf(ActionResult.Toast::class, ActionResult.Refresh::class, ActionResult.OpenSurface::class, ActionResult.OpenItem::class, ActionResult.ShowForm::class),
            results.map { it!!::class },
        )
    }

    @Test
    fun `a home row takes the cards and rows in order, a catalogue title kept as one`() {
        val offers = homeOffers(Blocks.doc(example("title-and-player.json")).blocks)
        assertTrue(offers.isNotEmpty())
        assertEquals("each offer once", offers.size, offers.map { it.key }.toSet().size)
        val played = offers.filter { it.action?.type == "play" }
        assertTrue(played.isNotEmpty() && played.all { it.itemId != null })
        assertTrue(offers.filter { it.action?.type == "open_surface" }.all { it.itemId == null })
        assertEquals(3, homeOffers(Blocks.doc(example("downloads-queue.json")).blocks, max = 3).size)
    }

    @Test
    fun `an unknown block without essential is simply left out`() {
        val o = Wire.parseToJsonElement("""{"type":"hologram","since":2}""").jsonObject
        assertEquals(null, Blocks.block(o))
        val e = Wire.parseToJsonElement("""{"type":"timeline","since":2,"essential":true}""").jsonObject
        assertEquals(Block.UpdateNeeded, Blocks.block(e))
    }

    @Test
    fun `the downloads page of version 2 reads its new blocks and leaves the web's inputs out`() {
        val doc = Blocks.doc(example("downloads-v2.json"))
        assertTrue(doc.liveS > 0)
        val kinds = doc.blocks.map { it::class.simpleName }
        val header = doc.blocks.filterIsInstance<Block.Header>().single()
        assertTrue(header.stats.all { it.live && it.id != null })
        assertTrue(header.actions.size in 1..4)
        val tabs = doc.blocks.filterIsInstance<Block.Tabs>().single()
        assertEquals("scope", tabs.param)
        assertTrue(tabs.items.any { it.value == tabs.selected })
        assertTrue(kinds.toString(), doc.blocks.any { it is Block.Feature })
        val chart = doc.blocks.filterIsInstance<Block.Chart>().single()
        assertTrue(chart.points.isNotEmpty() && chart.points.size <= 120)
        assertTrue("the file inputs are the web's", doc.blocks.none { it == Block.UpdateNeeded })
        assertTrue("the notice kept for the TV is there", doc.blocks.any { it is Block.Notice })
        val rows = doc.blocks.filterIsInstance<Block.Section>().flatMap { it.blocks }.filterIsInstance<Block.Rows>().flatMap { it.items }
        assertTrue(rows.any { it.live && it.actions.isNotEmpty() })
        assertTrue(rows.any { it.meta.isNotEmpty() })
    }

    @Test
    fun `a search page puts its field first, its results after it`() {
        val doc = Blocks.doc(example("search.json"))
        val i = doc.blocks.indexOfFirst { it is Block.Search }
        assertTrue(i >= 0)
        val search = doc.blocks[i] as Block.Search
        assertTrue(search.param.isNotBlank() && search.minLength >= 1 && search.debounceMs > 0)
        assertTrue("results follow the field", doc.blocks.drop(i + 1).any { it is Block.Rows })
    }

    @Test
    fun `live patches read, an unknown id among them`() {
        val p = Wire.decodeFromString(LivePatches.serializer(), File(EXAMPLES, "live.json").readText())
        assertEquals(false, p.reload)
        assertTrue(p.patches.any { it.points != null })
        assertTrue(p.patches.any { it.progress_label != null })
        assertEquals("ids are unique", p.patches.size, p.patches.map { it.id }.toSet().size)
    }

    @Test
    fun `a block kept for other clients is left out`() {
        val o = Wire.parseToJsonElement("""{"type":"notice","text":"x","clients":["web"]}""").jsonObject
        assertEquals(null, Blocks.block(o))
        val tv = Wire.parseToJsonElement("""{"type":"notice","text":"x","clients":["tv","web"]}""").jsonObject
        assertNotNull(Blocks.block(tv))
    }

    private companion object {
        val EXAMPLES = listOf("../../api/surfaces/examples", "../api/surfaces/examples", "api/surfaces/examples").map(::File).first { it.isDirectory }
    }
}
