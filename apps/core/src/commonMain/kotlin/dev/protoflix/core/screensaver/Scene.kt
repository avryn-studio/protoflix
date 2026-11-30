package dev.protoflix.core.screensaver

import dev.protoflix.core.api.Wire
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * What the screen saver shows for this account (ADR 0043, api/screensaver/scene.schema.json): the module
 * `screensaver` writes it, the TV draws it. A card of a kind this app does not know is skipped.
 */
@Serializable
data class Scene(
    val version: Int = 1,
    val refresh_s: Int = 300,
    val settings: SceneSettings = SceneSettings(),
    val backdrops: List<Backdrop> = emptyList(),
    /** Kept raw: each is read by its `kind`, see [cards]. */
    val cards: List<JsonObject> = emptyList(),
) {
    /** The cards this app knows, in the server's order. */
    fun cards(): List<SceneCard> = cards.mapNotNull { o ->
        runCatching {
            when (o["kind"]?.jsonPrimitive?.content) {
                "weather" -> Wire.decodeFromJsonElement(SceneCard.Weather.serializer(), o)
                "entities" -> Wire.decodeFromJsonElement(SceneCard.Entities.serializer(), o)
                "tasks" -> Wire.decodeFromJsonElement(SceneCard.Tasks.serializer(), o)
                "tonight" -> Wire.decodeFromJsonElement(SceneCard.Tonight.serializer(), o)
                else -> null
            }
        }.getOrNull()
    }
}

@Serializable
data class SceneSettings(
    /** Minutes without a key before the screen saver in the app; 0: never. */
    val idle_min: Int = 5,
    val seconds: Boolean = true,
    val slide_s: Int = 40,
    val night: Night? = Night(),
)

/** "HH:MM" to "HH:MM", the TV's own time; may run past midnight. */
@Serializable
data class Night(val from: String = "23:00", val to: String = "07:00") {
    fun covers(minuteOfDay: Int): Boolean {
        val a = minutes(from) ?: return false
        val b = minutes(to) ?: return false
        return if (a <= b) minuteOfDay in a until b else minuteOfDay >= a || minuteOfDay < b
    }

    private fun minutes(s: String): Int? {
        val p = s.split(':')
        return if (p.size == 2) (p[0].toIntOrNull() ?: return null) * 60 + (p[1].toIntOrNull() ?: return null) else null
    }
}

@Serializable
data class Backdrop(val url: String, val source: String = "library", val title: String? = null, val item_id: String? = null)

sealed interface SceneCard {
    @Serializable
    data class Weather(
        val kind: String = "weather",
        val place: String = "",
        val now: Conditions,
        val today: Today? = null,
        val hours: List<Hour> = emptyList(),
    ) : SceneCard

    @Serializable
    data class Conditions(val temp_c: Double, val code: Int, val is_day: Boolean = true)

    @Serializable
    data class Today(val min_c: Double? = null, val max_c: Double? = null, val rain_mm: Double? = null, val sunrise: String? = null, val sunset: String? = null)

    @Serializable
    data class Hour(val at: String, val temp_c: Double, val code: Int)

    @Serializable
    data class Entities(val kind: String = "entities", val title: String? = null, val items: List<Entity> = emptyList()) : SceneCard

    @Serializable
    data class Entity(val label: String, val value: String, val icon: String? = null, val tone: String? = null)

    @Serializable
    data class Tasks(val kind: String = "tasks", val title: String = "", val items: List<Task> = emptyList(), val more: Int = 0) : SceneCard

    @Serializable
    data class Task(val text: String, val done: Boolean = false)

    @Serializable
    data class Tonight(val kind: String = "tonight", val next: Pick? = null, val new: List<Pick> = emptyList()) : SceneCard

    @Serializable
    data class Pick(val item_id: String, val title: String, val subtitle: String? = null, val image: String? = null)
}
