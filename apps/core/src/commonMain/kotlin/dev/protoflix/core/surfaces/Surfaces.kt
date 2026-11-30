package dev.protoflix.core.surfaces

import dev.protoflix.core.api.Wire
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.floatOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/*
 * The surfaces of the server's modules (ADR 0030): what a module shows on the TV, in a short fixed vocabulary of
 * blocks this app draws in its own way. A module that uses only these blocks appears here without a new version of
 * the app. What this version does not know (a block, a field, a placement) is passed over, never an error.
 */

/** The version of the blocks this app draws, announced to the server. */
const val BLOCKS_VERSION = 2

/** Where a surface goes. Any other placement is one this version does not know. */
object Placement {
    const val NAV = "nav"
    const val HOME = "home"
    const val TITLE = "title"
    const val TITLE_ACTION = "title.action"
    const val PLAYER = "player"
    val known = setOf(NAV, HOME, TITLE, TITLE_ACTION, PLAYER)
}

@Serializable
data class SurfaceRef(
    val module: String,
    val name: String,
    val placement: String,
    val label: String = "",
    val icon: String? = null,
    /** The module's own icon (ADR 0058): SVG path data in a 24 box, checked by the server; [icon] stands in without it. */
    val icon_paths: List<String> = emptyList(),
    val refresh_s: Int = 0,
    /** The module's name, and where it was installed from (`official` or a community source's name), when the server says. */
    val module_name: String? = null,
    val module_source: String? = null,
)

@Serializable
data class SurfaceList(val surfaces: List<SurfaceRef> = emptyList())

/** An image the server already resolved: the catalogue's artwork or a file of the module, never an outside address. */
@Serializable
data class SurfaceImage(val url: String? = null)

@Serializable
data class SurfaceAction(
    val type: String,
    val item_id: String? = null,
    val surface: String? = null,
    val params: Map<String, JsonElement> = emptyMap(),
    val action: String? = null,
    val confirm: String? = null,
    val destructive: Boolean = false,
)

/** Version 2: one of the four things a row or a card offers, shown in a panel when OK is pressed on it. */
@Serializable
data class RowAction(val label: String = "", val icon: String? = null, val action: SurfaceAction)

/** Version 2: a label and its value, as the web shows them under a row. */
@Serializable
data class MetaPair(val label: String = "", val value: String = "", val icon: String? = null)

/** Version 2: the poster or backdrop of the work a row is about. */
@Serializable
data class SurfaceMedia(val image: SurfaceImage? = null, val shape: String = "poster")

@Serializable
data class SurfaceRow(
    val id: String = "",
    val title: String = "",
    val detail: String? = null,
    val value: String? = null,
    val progress: Float? = null,
    val tone: String = "neutral",
    val image: SurfaceImage? = null,
    val action: SurfaceAction? = null,
    val progress_label: String? = null,
    val meta: List<MetaPair> = emptyList(),
    val media: SurfaceMedia? = null,
    val actions: List<RowAction> = emptyList(),
    val live: Boolean = false,
)

@Serializable
data class SurfaceCard(
    val id: String = "",
    val title: String = "",
    val subtitle: String? = null,
    val badge: String? = null,
    val progress: Float? = null,
    val tone: String = "neutral",
    val image: SurfaceImage? = null,
    val action: SurfaceAction? = null,
    val progress_label: String? = null,
    val meta: List<MetaPair> = emptyList(),
    val media: SurfaceMedia? = null,
    val actions: List<RowAction> = emptyList(),
    val live: Boolean = false,
)

@Serializable
data class SurfaceStat(val label: String = "", val value: String = "", val tone: String = "neutral", val id: String? = null, val live: Boolean = false)

@Serializable
data class SurfaceTab(val value: String = "", val label: String = "", val icon: String? = null, val badge: String? = null)

/** Version 2: what changed in the live parts of a page, by id; points replace a chart's series. */
@Serializable
data class LivePatch(
    val id: String,
    val progress: Float? = null,
    val progress_label: String? = null,
    val value: String? = null,
    val detail: String? = null,
    val tone: String? = null,
    val badge: String? = null,
    val points: List<Float>? = null,
)

@Serializable
data class LivePatches(val patches: List<LivePatch> = emptyList(), val reload: Boolean = false)

@Serializable
data class SurfaceButton(val label: String = "", val icon: String? = null, val style: String = "secondary", val action: SurfaceAction? = null)

@Serializable
data class SurfaceChoice(val value: String = "", val label: String = "")

@Serializable
data class SurfaceField(
    val key: String,
    val label: String = "",
    val type: String = "text",
    val value: JsonElement? = null,
    val required: Boolean = false,
    val min: Int? = null,
    val max: Int? = null,
    val choices: List<SurfaceChoice> = emptyList(),
    val help: String? = null,
    val max_length: Int? = null,
)

@Serializable
data class SurfaceSubmit(val label: String = "", val action: SurfaceAction? = null)

/** The blocks of versions 1 and 2. */
sealed interface Block {
    /** Version 2: the top of a page, with its picture, colour, figures and actions. */
    data class Header(
        val title: String, val subtitle: String?, val icon: String?, val art: SurfaceImage?, val accent: String?,
        val stats: List<SurfaceStat>, val actions: List<RowAction>,
    ) : Block

    /** Version 2: one large card, like the home's top floor. */
    data class Feature(
        val id: String, val title: String, val subtitle: String?, val text: String?, val art: SurfaceImage?, val media: SurfaceMedia?,
        val badge: String?, val progress: Float?, val progressLabel: String?, val tone: String, val meta: List<MetaPair>,
        val actions: List<RowAction>, val action: SurfaceAction?,
    ) : Block

    /** Version 2: a choice that sets a parameter of the page, which is then read again. */
    data class Tabs(val param: String, val selected: String, val items: List<SurfaceTab>) : Block

    /** Version 2: a query set as a parameter of the page; its results are the blocks after it in the same parent. */
    data class Search(val param: String, val value: String, val placeholder: String?, val minLength: Int, val debounceMs: Int) : Block

    /** Version 2: a curve at a regular step, 120 points at most. */
    data class Chart(val id: String, val label: String, val unit: String?, val stepS: Int, val points: List<Float>, val value: String?, val accent: String?) : Block

    data class Section(val title: String?, val subtitle: String?, val blocks: List<Block>) : Block
    data class Rows(val items: List<SurfaceRow>) : Block
    data class Cards(val shape: String, val items: List<SurfaceCard>) : Block
    data class Stats(val items: List<SurfaceStat>) : Block
    data class Text(val text: String) : Block
    data class Actions(val items: List<SurfaceButton>) : Block
    data class Form(val id: String, val fields: List<SurfaceField>, val submit: SurfaceSubmit?) : Block
    data class Empty(val title: String, val text: String?) : Block
    data class Notice(val text: String, val tone: String) : Block

    /** A block the module marked essential that this version cannot draw: say the app wants updating. */
    data object UpdateNeeded : Block
}

data class SurfaceDoc(val title: String?, val refreshS: Int, val stale: Boolean, val blocks: List<Block>, val liveS: Int = 0)

/** What a module answers to an action. */
sealed interface ActionResult {
    data class Toast(val text: String, val tone: String) : ActionResult
    data object Refresh : ActionResult
    data class OpenSurface(val surface: String, val params: Map<String, JsonElement>) : ActionResult
    data class OpenItem(val itemId: String) : ActionResult
    data class ShowForm(val form: Block.Form) : ActionResult
}

/** Reads blocks as the server sends them, keeping what this version knows. */
object Blocks {
    /** Bounds a server already applies; kept here so a faulty answer cannot weigh on the TV. */
    private const val MAX_ITEMS = 200
    private const val MAX_DEPTH = 4

    fun doc(o: JsonObject): SurfaceDoc = SurfaceDoc(
        title = o.str("title"),
        refreshS = o["refresh_s"]?.jsonPrimitive?.intOrNull ?: 0,
        stale = o["stale"]?.jsonPrimitive?.booleanOrNull ?: false,
        blocks = list(o["blocks"], 0),
        liveS = o["live_s"]?.jsonPrimitive?.intOrNull ?: 0,
    )

    fun list(e: JsonElement?, depth: Int): List<Block> {
        val arr = e as? JsonArray ?: return emptyList()
        return arr.mapNotNull { (it as? JsonObject)?.let { o -> block(o, depth) } }.distinctUpdateNeeded()
    }

    fun block(o: JsonObject, depth: Int = 0): Block? {
        val since = o["since"]?.jsonPrimitive?.intOrNull ?: 1
        val essential = o["essential"]?.jsonPrimitive?.booleanOrNull ?: false
        // A part kept for other clients (a file to send is the web's): the server removes it, this is a safeguard.
        val clients = (o["clients"] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
        if (clients != null && "tv" !in clients) return null
        val known = since <= BLOCKS_VERSION
        val b: Block? = if (!known) null else runCatching {
            when (o.str("type")) {
                "section" -> if (depth >= MAX_DEPTH) null else Block.Section(o.str("title"), o.str("subtitle"), list(o["blocks"], depth + 1))
                "list" -> Block.Rows(items<SurfaceRow>(o["items"]))
                "cards" -> Block.Cards(o.str("shape") ?: "wide", items<SurfaceCard>(o["items"]))
                "stats" -> Block.Stats(items<SurfaceStat>(o["items"]))
                "text" -> o.str("text")?.let { Block.Text(it) }
                "actions" -> Block.Actions(items<SurfaceButton>(o["items"]))
                "form" -> form(o)
                "empty" -> Block.Empty(o.str("title").orEmpty(), o.str("text"))
                "notice" -> o.str("text")?.let { Block.Notice(it, o.str("tone") ?: "neutral") }
                "header" -> o.str("title")?.let { t ->
                    Block.Header(t, o.str("subtitle"), o.str("icon"), obj<SurfaceImage>(o["art"]), o.str("accent"), items<SurfaceStat>(o["stats"]), items<RowAction>(o["actions"]).take(4))
                }
                "feature" -> o.str("title")?.let { t ->
                    Block.Feature(
                        o.str("id").orEmpty(), t, o.str("subtitle"), o.str("text"), obj<SurfaceImage>(o["art"]), obj<SurfaceMedia>(o["media"]),
                        o.str("badge"), o["progress"]?.jsonPrimitive?.floatOrNull, o.str("progress_label"), o.str("tone") ?: "neutral",
                        items<MetaPair>(o["meta"]).take(6), items<RowAction>(o["actions"]).take(4), obj<SurfaceAction>(o["action"]),
                    )
                }
                "tabs" -> o.str("param")?.let { p -> Block.Tabs(p, o.str("selected").orEmpty(), items<SurfaceTab>(o["items"])) }
                "search" -> o.str("param")?.let { p ->
                    Block.Search(p, o.str("value").orEmpty(), o.str("placeholder"), o["min_length"]?.jsonPrimitive?.intOrNull ?: 2, o["debounce_ms"]?.jsonPrimitive?.intOrNull ?: 500)
                }
                "chart" -> o.str("label")?.let { l ->
                    Block.Chart(
                        o.str("id").orEmpty(), l, o.str("unit"), o["step_s"]?.jsonPrimitive?.intOrNull ?: 0,
                        (o["points"] as? JsonArray).orEmpty().take(120).mapNotNull { (it as? JsonPrimitive)?.floatOrNull }, o.str("value"), o.str("accent"),
                    )
                }
                else -> null
            }
        }.getOrNull()
        return b ?: if (essential) Block.UpdateNeeded else null
    }

    fun form(o: JsonObject): Block.Form = Block.Form(
        id = o.str("id").orEmpty(),
        fields = items<SurfaceField>(o["fields"]).filter { it.type in setOf("bool", "int", "text", "choice") },
        submit = o["submit"]?.let { runCatching { Wire.decodeFromJsonElement<SurfaceSubmit>(it) }.getOrNull() },
    )

    fun result(o: JsonObject): ActionResult? = runCatching {
        when (o.str("type")) {
            "toast" -> o.str("text")?.let { ActionResult.Toast(it, o.str("tone") ?: "neutral") }
            "refresh" -> ActionResult.Refresh
            "open_surface" -> o.str("surface")?.let { s -> ActionResult.OpenSurface(s, (o["params"] as? JsonObject).orEmpty()) }
            "open_item" -> o.str("item_id")?.let { ActionResult.OpenItem(it) }
            "form" -> (o["form"] as? JsonObject)?.let { ActionResult.ShowForm(form(it)) }
            else -> null
        }
    }.getOrNull()

    private inline fun <reified T> obj(e: JsonElement?): T? = e?.let { runCatching { Wire.decodeFromJsonElement<T>(it) }.getOrNull() }

    /** Each item read on its own: one the app cannot read is left out, not the whole block. */
    private inline fun <reified T> items(e: JsonElement?): List<T> =
        (e as? JsonArray).orEmpty().take(MAX_ITEMS).mapNotNull { runCatching { Wire.decodeFromJsonElement<T>(it) }.getOrNull() }

    private fun JsonObject.str(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull

    /** One "update the app" line is enough, however many blocks need it. */
    private fun List<Block>.distinctUpdateNeeded(): List<Block> {
        var seen = false
        return filter { b -> if (b == Block.UpdateNeeded) !seen.also { seen = true } else true }
    }
}

/**
 * What a home row of a module offers: its cards and rows in their order. One that opens or plays a catalogue title
 * names it, so the home shows that title as it shows any other.
 */
data class HomeOffer(val key: String, val title: String, val subtitle: String?, val imageUrl: String?, val itemId: String?, val action: SurfaceAction?)

fun homeOffers(blocks: List<Block>, max: Int = 24): List<HomeOffer> {
    val out = ArrayList<HomeOffer>()
    fun walk(list: List<Block>) {
        for (b in list) {
            if (out.size >= max) return
            when (b) {
                is Block.Section -> walk(b.blocks)
                is Block.Cards -> b.items.forEach { c -> out += HomeOffer(c.id.ifBlank { c.title }, c.title, c.subtitle ?: c.badge, c.image?.url, c.action?.catalogItem(), c.action) }
                is Block.Rows -> b.items.forEach { r -> out += HomeOffer(r.id.ifBlank { r.title }, r.title, r.detail, r.image?.url, r.action?.catalogItem(), r.action) }
                else -> Unit
            }
        }
    }
    walk(blocks)
    return out.take(max).distinctBy { it.key }
}

/** The catalogue title an action leads to, if it leads to one. */
fun SurfaceAction.catalogItem(): String? = item_id?.takeIf { type == "open_item" || type == "play" }

/** A parameter as the server's query wants it: p.<key>=<value>. */
fun JsonElement.paramText(): String = (this as? JsonPrimitive)?.contentOrNull ?: toString()

internal fun JsonElement.asObjectOrNull(): JsonObject? = runCatching { jsonObject }.getOrNull()
internal fun JsonElement.asArrayOrNull(): JsonArray? = runCatching { jsonArray }.getOrNull()
