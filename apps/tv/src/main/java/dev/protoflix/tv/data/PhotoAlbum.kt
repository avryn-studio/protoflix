package dev.protoflix.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Photo
import java.time.LocalDateTime
import java.time.OffsetDateTime
import java.time.YearMonth

/** When it was taken, or else when it was sent. */
val Photo.moment: LocalDateTime?
    get() = taken_at?.let { runCatching { LocalDateTime.parse(it) }.getOrNull() }
        ?: runCatching { OffsetDateTime.parse(created_at).toLocalDateTime() }.getOrNull()

val Photo.month: YearMonth? get() = moment?.let { YearMonth.from(it) }

/**
 * The account's photos as far as they were read, shared by the page and the viewer so both walk the same list. It
 * belongs to one account: another one signed in on the TV starts from nothing.
 */
object PhotoAlbum {
    val photos = mutableStateListOf<Photo>()
    var total by mutableStateOf<Int?>(null)
        private set
    private var cursor: String? = null
    private var owner: String? = null
    private var loading = false

    fun of(account: String?) = apply {
        if (account != owner) {
            owner = account
            photos.clear()
            total = null
            cursor = null
        }
    }

    val complete: Boolean get() = total != null && cursor == null

    /** The next page, unless one is on its way or all were read. */
    suspend fun more(api: Api) {
        if (loading || complete) return
        loading = true
        try {
            val page = api.photos(cursor)
            val have = photos.mapTo(HashSet()) { it.id }
            photos.addAll(page.items.filterNot { it.id in have })
            cursor = page.next_cursor
            total = page.total
        } finally {
            loading = false
        }
    }

    /** Read again from the top: photos sent since then come first. */
    suspend fun refresh(api: Api) {
        if (loading) return
        val page = runCatching { api.photos(null) }.getOrNull() ?: return
        if (page.items.map { it.id } == photos.take(page.items.size).map { it.id } && page.total == total) return
        photos.clear()
        photos.addAll(page.items)
        cursor = page.next_cursor
        total = page.total
    }
}

/** Photos by month, newest first, as the server sends them: each month once, with the index of its first photo. */
fun monthsOf(photos: List<Photo>): List<Pair<YearMonth?, IntRange>> {
    val out = ArrayList<Pair<YearMonth?, IntRange>>()
    var start = 0
    for (i in 1..photos.size) {
        if (i == photos.size || photos[i].month != photos[start].month) {
            out.add(photos[start].month to (start until i))
            start = i
        }
    }
    return out
}
